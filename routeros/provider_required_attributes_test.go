package routeros

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	tfstate "github.com/hashicorp/terraform-plugin-testing/terraform"
)

// requiredAttributes has the attributes that were optional in release 2.7.0
// and that RouterOS refuses to add an item without.
var requiredAttributes = map[string][]string{
	"routeros_interface_eoip":                 {"remote_address"},
	"routeros_interface_ethernet_switch_vlan": {"vlan_id"},
	"routeros_interface_gre":                  {"remote_address"},
	"routeros_interface_gre6":                 {"remote_address"},
	"routeros_interface_ipip":                 {"remote_address"},
	"routeros_interface_l2tp_client":          {"connect_to", "user"},
	"routeros_interface_lte_apn":              {"apn"},
	"routeros_interface_ovpn_server":          {"user"},
	"routeros_interface_pppoe_server":         {"service", "user"},
	"routeros_interface_vlan":                 {"vlan_id"},
	"routeros_interface_vxlan":                {"vni"},
	"routeros_interface_vxlan_vteps":          {"remote_ip"},
	"routeros_ip_dhcp_server_option_matcher":  {"matching_type", "server", "value"},
	"routeros_ip_nat_pmp_interfaces":          {"type"},
	"routeros_ip_traffic_flow_target":         {"dst_address"},
	"routeros_ip_upnp_interfaces":             {"type"},
	"routeros_routing_bgp_vpn":                {"instance", "label_allocation_policy", "vrf"},
	"routeros_routing_ospf_area_range":        {"prefix"},
	"routeros_wifi_security_multi_passphrase": {"passphrase"},
}

func TestRequiredAttributes(t *testing.T) {
	for name, attrs := range requiredAttributes {
		diags := Provider().ResourcesMap[name].Validate(terraform.NewResourceConfigRaw(map[string]any{}))
		for _, attr := range attrs {
			if !slices.ContainsFunc(diags, func(d diag.Diagnostic) bool {
				return d.Summary == "Missing required argument" && strings.Contains(d.Detail, `"`+attr+`"`)
			}) {
				t.Errorf("%s without %s passes validation: %v", name, attr, diags)
			}
		}
	}
}

// An item on a router can have these values, so a configuration has to take them.
func TestRequiredAttributeValues(t *testing.T) {
	for _, c := range []struct {
		name, attr string
		value      any
		valid      bool
	}{
		{"routeros_routing_ospf_area_range", "prefix", "", true},
		{"routeros_routing_ospf_area_range", "prefix", "192.0.2.0/24", true},
		{"routeros_routing_ospf_area_range", "prefix", "192.0.2.0", false},
		{"routeros_interface_l2tp_client", "user", "", true},
		{"routeros_interface_ovpn_server", "user", "", true},
		{"routeros_interface_pppoe_server", "user", "", true},
		{"routeros_interface_pppoe_server", "service", "", true},
		{"routeros_interface_lte_apn", "apn", "", true},
		{"routeros_ip_dhcp_server_option_matcher", "server", "all", true},
		{"routeros_interface_ethernet_switch_vlan", "vlan_id", 0, true},
		{"routeros_interface_ethernet_switch_vlan", "vlan_id", 4095, true},
		{"routeros_interface_ethernet_switch_vlan", "vlan_id", 4096, false},
	} {
		s := Provider().ResourcesMap[c.name].Schema[c.attr]
		var errs []error
		if s.ValidateFunc != nil {
			_, errs = s.ValidateFunc(c.value, c.attr)
		}
		if (len(errs) == 0) != c.valid {
			t.Errorf("%s %s = %#v: %v, want valid: %v", c.name, c.attr, c.value, errs, c.valid)
		}
	}
}

func TestTunnelRemoteAddress(t *testing.T) {
	for v, valid := range map[string]bool{
		"192.0.2.1": true, "0.0.0.0": true, "192.0.2.1@vrf1": true, "2001:db8::1": true, "::": true,
		"::@vrf1": true, "fe80::1%ether1": true, "fe80::1%bridge 1@vrf1": true, "fe80::1%<pppoe-x>": true,
		"peer.example.net": true, "peer.example.net@vrf1": true, "ether1": true, "a_b": true, "-x": true, "ü": true,
		"": false, "@vrf1": false, "192.0.2.1@": false, "192.0.2.1,192.0.2.2": false, "192.0.2.0/24": false,
		"2001:db8::/64": false, "bridge 1": false, "wg/home": false, "<pppoe-x>": false, "peer.example.net%ether1": false,
		"2001:db8:::1": false, "2001:db8::g": false, "192.0.2.1:80": false, "a@@b": false, "a;b": false,
	} {
		if _, errs := validateTunnelRemoteAddress(v, "remote_address"); (len(errs) == 0) != valid {
			t.Errorf("%q: %v, want valid: %v", v, errs, valid)
		}
	}
	for _, c := range []struct {
		old, new string
		want     bool
	}{
		{"192.0.2.1", "192.0.2.1@main", true},
		{"peer.example.net", "peer.example.net@main", true},
		{"2001:db8::1", "2001:DB8:0::1", true},
		{"2001:db8::1@vrf1", "2001:DB8:0::1@vrf1", true},
		{"2001:db8::1%ether1@vrf1", "2001:DB8::1%ether1@vrf1", true},
		{"::@vrf1", "::%ether1@vrf1", true},
		{"2001:db8::1@vrf1", "2001:DB8::1@vrf2", false},
		{"2001:db8::1%ether1", "2001:db8::1%ether2", false},
		{"192.0.2.1@vrf1", "192.0.2.1", false},
		{"192.0.2.1", "192.0.2.1@vrf1", false},
		{"192.0.2.1", "192.0.2.2", false},
		{"", "::", false},
	} {
		if got := tunnelRemoteAddressEqual("", c.old, c.new, nil); got != c.want {
			t.Errorf("%q and %q: equal %v, want %v", c.old, c.new, got, c.want)
		}
	}

	// A GRE6 or IPIPv6 tunnel with "::" reports "", or "@vrf1" with a VRF.
	d := ResourceInterfaceGre6().Data(&terraform.InstanceState{ID: "*1"})
	for _, c := range []struct {
		old, new string
		want     bool
	}{
		{"", "::", true}, {"", "::@main", true}, {"", "::%ether1", true}, {"@vrf1", "::@vrf1", true},
		{"", "::@vrf1", false}, {"@vrf1", "::", false}, {"", "2001:db8::1", false}, {"", "peer.example.net", false},
	} {
		if got := tunnelRemoteAddressEqual("", c.old, c.new, d); got != c.want {
			t.Errorf("on the router %q and %q: equal %v, want %v", c.old, c.new, got, c.want)
		}
	}
}

// The plan asks for the instance of a BGP connection only to add one, and only
// for a RouterOS that needs it.
func TestBgpConnectionInstanceNeeded(t *testing.T) {
	const name = "routeros_routing_bgp_connection"
	version := RouterOSVersion
	t.Cleanup(func() { RouterOSVersion = version })
	server := schema.NewGRPCProviderServer(Provider())
	ty := Provider().ResourcesMap[name].CoreConfigSchema().ImpliedType()
	encode := func(v cty.Value) *tfprotov5.DynamicValue {
		b, err := msgpack.Marshal(v, ty)
		if err != nil {
			t.Fatal(err)
		}
		return &tfprotov5.DynamicValue{MsgPack: b}
	}
	for _, c := range []struct {
		name, version string
		instance      cty.Value
		exists, fails bool
	}{
		{"new without", "7.25.3", cty.NullVal(cty.String), false, true},
		{"new without on 7.20", "7.20", cty.NullVal(cty.String), false, true},
		{"new without on a testing release", "7.26rc2", cty.NullVal(cty.String), false, true},
		{"new with", "7.25.3", cty.StringVal("main"), false, false},
		{"new with one not known yet", "7.25.3", cty.UnknownVal(cty.String), false, false},
		{"new without on 7.19", "7.19.6", cty.NullVal(cty.String), false, false},
		{"new without on an unknown version", "", cty.NullVal(cty.String), false, false},
		{"exists", "7.25.3", cty.NullVal(cty.String), true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			RouterOSVersion = c.version
			config := nullAttributes(ty)
			for k, at := range config { // no blocks
				if at.Type().IsListType() && at.Type().ElementType().IsObjectType() {
					config[k] = cty.ListValEmpty(at.Type().ElementType())
				}
			}
			config["name"], config["instance"] = cty.StringVal("peer"), c.instance
			prior := cty.NullVal(ty)
			if c.exists {
				config["id"] = cty.StringVal("*1")
				state := cty.ObjectVal(config).AsValueMap()
				state["instance"] = cty.StringVal("main")
				prior = cty.ObjectVal(state)
			}
			resp, err := server.PlanResourceChange(context.Background(), &tfprotov5.PlanResourceChangeRequest{
				TypeName: name, PriorState: encode(prior), ProposedNewState: encode(cty.ObjectVal(config)),
				Config: encode(cty.ObjectVal(config)),
			})
			if err != nil {
				t.Fatal(err)
			}
			failed := slices.ContainsFunc(resp.Diagnostics, func(d *tfprotov5.Diagnostic) bool {
				return strings.Contains(d.Summary+d.Detail, "instance is missing")
			})
			if failed != c.fails || (!c.fails && len(resp.Diagnostics) != 0) {
				t.Errorf("diagnostics %v, want the instance asked for: %v", resp.Diagnostics, c.fails)
			}
		})
	}
}

// Items with values RouterOS reads back in another form, not at all or empty
// can be added and imported, and plan nothing afterwards.
func TestAccRequiredAttributes(t *testing.T) {
	config := `
resource "routeros_interface_bridge" "test" {
  name = "t048-bridge"
}

resource "routeros_interface_eoip" "test" {
  name           = "t048-eoip"
  tunnel_id      = 48
  remote_address = "peer.example.net"
  disabled       = true
}

resource "routeros_interface_gre" "test" {
  name           = "t048-gre"
  remote_address = "192.0.2.2@main"
  disabled       = true
}

resource "routeros_interface_ipip" "test" {
  name           = "t048-ipip"
  remote_address = "0.0.0.0"
  disabled       = true
}

resource "routeros_interface_gre6" "test" {
  name           = "t048-gre6"
  remote_address = "2001:DB8::2"
  disabled       = true
}

resource "routeros_interface_gre6" "any" {
  name           = "t048-gre6-any"
  remote_address = "::"
  disabled       = true
}

resource "routeros_interface_bridge" "remote" {
  name = "t048 remote"
}

resource "routeros_interface_gre6" "interface" {
  name           = "t048-gre6-if"
  remote_address = "FE80:0::1%${routeros_interface_bridge.remote.name}"
  disabled       = true
}

resource "routeros_ip_vrf" "test" {
  name       = "t048-vrf"
  interfaces = ["none"]
}

resource "routeros_interface_gre6" "vrf" {
  name           = "t048-gre6-vrf"
  remote_address = "::@${routeros_ip_vrf.test.name}"
  disabled       = true
}

resource "routeros_interface_l2tp_client" "test" {
  name       = "t048-l2tp"
  connect_to = "peer.example.net"
  user       = ""
  disabled   = true
}

resource "routeros_interface_lte_apn" "test" {
  name = "t048-apn"
  apn  = ""
}

resource "routeros_interface_ovpn_server" "test" {
  name     = "t048-ovpn"
  user     = ""
  disabled = true
}

resource "routeros_interface_pppoe_server" "test" {
  name     = "t048-pppoe"
  user     = "t048"
  service  = ""
  disabled = true
}

resource "routeros_interface_vlan" "test" {
  name      = "t048-vlan"
  interface = routeros_interface_bridge.test.name
  vlan_id   = 48
  disabled  = true
}

resource "routeros_ip_dhcp_server" "test" {
  name      = "t048-dhcp"
  interface = routeros_interface_bridge.test.name
  disabled  = true
}

resource "routeros_ip_dhcp_server_option_matcher" "test" {
  name          = "t048-matcher"
  code          = 60
  matching_type = "exact"
  server        = routeros_ip_dhcp_server.test.name
  value         = "0x01"
  disabled      = true
}

resource "routeros_ip_dhcp_server_option_matcher" "all" {
  name          = "t048-matcher-all"
  code          = 60
  matching_type = "substring"
  server        = "all"
  value         = "'t048'"
  disabled      = true
}

resource "routeros_routing_ospf_instance" "test" {
  name     = "t048-ospf"
  disabled = true
}

resource "routeros_routing_ospf_area" "test" {
  name     = "t048-area"
  instance = routeros_routing_ospf_instance.test.name
  disabled = true
}

resource "routeros_routing_ospf_area_range" "test" {
  area     = routeros_routing_ospf_area.test.name
  prefix   = ""
  disabled = true
}

resource "routeros_wifi_security_multi_passphrase" "test" {
  group      = "t048"
  passphrase = "t048-passphrase"
  disabled   = true
}
`
	// The values in the state after an apply and after an import.
	want := map[string]map[string]string{
		"routeros_interface_eoip.test":                 {"remote_address": "peer.example.net"},
		"routeros_interface_gre.test":                  {"remote_address": "192.0.2.2"},
		"routeros_interface_ipip.test":                 {"remote_address": "0.0.0.0"},
		"routeros_interface_gre6.test":                 {"remote_address": "2001:db8::2"},
		"routeros_interface_gre6.any":                  {"remote_address": "::"},
		"routeros_interface_gre6.interface":            {"remote_address": "fe80::1%t048 remote"},
		"routeros_interface_gre6.vrf":                  {"remote_address": "::@t048-vrf"},
		"routeros_interface_l2tp_client.test":          {"connect_to": "peer.example.net", "user": ""},
		"routeros_interface_lte_apn.test":              {"apn": ""},
		"routeros_interface_ovpn_server.test":          {"user": ""},
		"routeros_interface_pppoe_server.test":         {"user": "t048", "service": ""},
		"routeros_interface_vlan.test":                 {"vlan_id": "48"},
		"routeros_ip_dhcp_server_option_matcher.test":  {"matching_type": "exact", "server": "t048-dhcp", "value": "0x01"},
		"routeros_ip_dhcp_server_option_matcher.all":   {"matching_type": "substring", "server": "all", "value": "'t048'"},
		"routeros_routing_ospf_area_range.test":        {"prefix": ""},
		"routeros_wifi_security_multi_passphrase.test": {"passphrase": "t048-passphrase"},
	}
	steps := []resource.TestStep{{Config: providerConfig + config}}
	var checks []resource.TestCheckFunc
	for _, address := range slices.Sorted(maps.Keys(want)) {
		for k, v := range want[address] {
			checks = append(checks, resource.TestCheckResourceAttr(address, k, v))
		}
		steps = append(steps, resource.TestStep{
			ResourceName: address,
			ImportState:  true,
			ImportStateCheck: func(states []*tfstate.InstanceState) error {
				if len(states) != 1 {
					return fmt.Errorf("%s: %d items imported, want 1", address, len(states))
				}
				for k, v := range want[address] {
					if got := states[0].Attributes[k]; got != v {
						return fmt.Errorf("%s: %s of the imported item is %q, want %q", address, k, got, v)
					}
				}
				return nil
			},
		})
	}
	steps[0].Check = resource.ComposeAggregateTestCheckFunc(checks...)
	// An update of another attribute of every item writes the same values again.
	for address := range want {
		checks = append(checks, resource.TestCheckResourceAttr(address, "comment", "t048"))
	}
	steps = append(steps, resource.TestStep{
		Config: providerConfig + strings.ReplaceAll(config, "\n}\n", "\n  comment = \"t048\"\n}\n"),
		Check:  resource.ComposeAggregateTestCheckFunc(checks...),
	})

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/interface/gre6", "routeros_interface_gre6"),
				Steps:             steps,
			})
		})
	}
}

// Without an instance the plan of a new BGP connection fails; one that exists
// keeps the instance it has.
func TestAccBgpConnectionInstanceNeeded(t *testing.T) {
	config := func(instance string) string {
		return providerConfig + `
resource "routeros_routing_bgp_instance" "test" {
  name = "t048-instance"
  as   = "65048"
}

resource "routeros_routing_bgp_connection" "test" {
  name     = "t048-connection"
  as       = "65048"
  disabled = true
  ` + instance + `
  local {
    role = "ebgp"
  }
  remote {
    address = "192.0.2.2"
  }
}
`
	}
	const connection = "routeros_routing_bgp_connection.test"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/routing/bgp/connection", "routeros_routing_bgp_connection"),
				Steps: []resource.TestStep{
					{Config: config(""), ExpectError: regexp.MustCompile("instance is missing"), PlanOnly: true},
					{
						Config: config("instance = routeros_routing_bgp_instance.test.name"),
						Check:  resource.TestCheckResourceAttr(connection, "instance", "t048-instance"),
					},
					{
						Config: strings.Replace(config(""), "disabled = true", "disabled = true\n  comment = \"t048\"", 1),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(connection, "comment", "t048"),
							testCheckRouterItemAttr(connection, "/routing/bgp/connection", "instance", "t048-instance"),
						),
					},
				},
			})
		})
	}
}
