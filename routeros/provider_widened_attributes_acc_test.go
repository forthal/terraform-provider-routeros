package routeros

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// widenedItem is an item with attributes that were a number or a bool.
type widenedItem struct {
	resource, path string
	label          string // "t049" if empty
	body           string // what does not change
	hardware       string // see testRequireHardware
	attrs          map[string]widenedValue
}

func (w widenedItem) address() string { return w.resource + "." + cmp.Or(w.label, "t049") }

// widenedValue is an attribute of a widenedItem: the number or the bool a
// configuration of a release has, what it takes now, how RouterOS reads that
// back, and what the router has once the attribute is left out.
type widenedValue struct{ number, word, router, leftOut string }

// Shared by the items of testAccWidenedConfig.
const testAccWidenedBase = `
resource "routeros_interface_bridge" "t049" {
  name = "t049w"
}

resource "routeros_ip_dhcp_server" "base" {
  name      = "t049w-base"
  interface = routeros_interface_bridge.t049.name
  disabled  = true
}
`

const testAccTunnelBody = `
  name       = "t049w-%s"
  connect_to = "192.0.2.1"
  user       = "t049w"
  password   = "t049w"
  disabled   = true
`

const testAccStpBody = `
  chain           = "forward"
  action          = "accept"
  mac_protocol    = "length"
  dst_mac_address = "01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF"
  disabled        = true
`

var widenedItems = []widenedItem{
	{resource: "routeros_interface_bridge_filter", path: "/interface/bridge/filter", body: testAccStpBody,
		attrs: map[string]widenedValue{
			"stp_forward_delay":   {"5", `"5-9"`, "5-9", ""},
			"stp_hello_time":      {"5", `"!5"`, "!5", ""},
			"stp_max_age":         {"5", `"!5-9"`, "!5-9", ""},
			"stp_port":            {"5", `"0x10"`, "16", ""},
			"stp_root_cost":       {"5", `"5-5"`, "5", ""},
			"stp_root_priority":   {"5", `"0-65535"`, "0-65535", ""},
			"stp_sender_priority": {"5", `"6"`, "6", ""},
		}},
	{resource: "routeros_interface_bridge_filter", label: "priority", path: "/interface/bridge/filter", body: `
  chain    = "forward"
  action   = "set-priority"
  disabled = true
`, attrs: map[string]widenedValue{"new_priority": {"5", `"from-ingress"`, "from-ingress", "from-ingress"}}},
	{resource: "routeros_interface_bridge_filter", label: "arp", path: "/interface/bridge/filter", body: `
  chain        = "forward"
  action       = "accept"
  mac_protocol = "arp"
  disabled     = true
`, attrs: map[string]widenedValue{
		"arp_hardware_type": {"1", `"!1"`, "!1", ""},
		"ingress_priority":  {"4", "0", "0", ""},
	}},
	{resource: "routeros_interface_bridge_filter", label: "vlan", path: "/interface/bridge/filter", body: `
  chain        = "forward"
  action       = "accept"
  mac_protocol = "vlan"
  disabled     = true
`, attrs: map[string]widenedValue{
		"vlan_id":       {"10", `"!0xa"`, "!10", ""},
		"vlan_priority": {"3", "0", "0", ""},
	}},
	{resource: "routeros_interface_ethernet_switch_rule", path: "/interface/ethernet/switch/rule", hardware: "switch",
		body: `
  switch       = "switch1"
  ports        = ["ether4"]
  mac_protocol = "ip"
  protocol     = "tcp"
  disabled     = true
`, attrs: map[string]widenedValue{
			"dst_port": {"80", `"80-90"`, "80-90", ""},
			"src_port": {"80", `"1024-65535"`, "1024-65535", ""},
		}},
	{resource: "routeros_interface_l2tp_client", path: "/interface/l2tp-client", body: fmt.Sprintf(testAccTunnelBody, "l2tp"),
		attrs: map[string]widenedValue{"keepalive_timeout": {"30", `"disabled"`, "disabled", "disabled"}}},
	{resource: "routeros_interface_ovpn_client", path: "/interface/ovpn-client", body: fmt.Sprintf(testAccTunnelBody, "ovpn"),
		attrs: map[string]widenedValue{"use_peer_dns": {"false", `"exclusively"`, "exclusively", "exclusively"}}},
	{resource: "routeros_interface_sstp_client", path: "/interface/sstp-client", body: fmt.Sprintf(testAccTunnelBody, "sstp"),
		attrs: map[string]widenedValue{"pfs": {"true", `"required"`, "required", "required"}}},
	{resource: "routeros_ip_dhcp_client_option", path: "/ip/dhcp-client/option", body: `
  name  = "t049w"
  value = "'t049'"
`, attrs: map[string]widenedValue{"code": {"77", `"client-id"`, "61", "-"}}},
	{resource: "routeros_ip_dhcp_server_option", path: "/ip/dhcp-server/option", body: `
  name  = "t049w"
  value = "'t049'"
`, attrs: map[string]widenedValue{"code": {"77", `"vendor-specific"`, "43", "-"}}},
	{resource: "routeros_ip_dhcp_server_option_matcher", path: "/ip/dhcp-server/matcher", body: `
  name          = "t049w"
  matching_type = "exact"
  server        = routeros_ip_dhcp_server.base.name
  value         = "0x01"
  disabled      = true
`, attrs: map[string]widenedValue{"code": {"60", `"vendor-specific"`, "43", "-"}}},
	{resource: "routeros_ip_dhcp_server", path: "/ip/dhcp-server", body: `
  name      = "t049w"
  interface = routeros_interface_bridge.t049.name
  disabled  = true
`, attrs: map[string]widenedValue{"client_mac_limit": {"5", `"unlimited"`, "", ""}}},
	{resource: "routeros_ip_dhcp_server_network", path: "/ip/dhcp-server/network", body: `
  address = "192.0.2.0/24"
`, attrs: map[string]widenedValue{"netmask": {"25", `"255.255.255.0"`, "24", ""}}},
	{resource: "routeros_ip_firewall_mangle", path: "/ip/firewall/mangle", body: `
  chain    = "prerouting"
  action   = "change-dscp"
  comment  = "t049w"
  disabled = true
`, attrs: map[string]widenedValue{"new_dscp": {"5", `"from-priority"`, "from-priority", "from-priority"}}},
	{resource: "routeros_ip_hotspot_user", path: "/ip/hotspot/user", body: `
  name = "t049w"
`, attrs: map[string]widenedValue{
		"address":      {"", `"192.0.2.5"`, "192.0.2.5", "192.0.2.5"},
		"mac_address":  {"", `"02-00-00-00-01-0a"`, "02:00:00:00:01:0A", "02:00:00:00:01:0A"},
		"limit_uptime": {"0", `"90"`, "1m30s", "1m30s"},
	}},
	{resource: "routeros_ipv6_dhcp_server", path: "/ipv6/dhcp-server", body: `
  name         = "t049w"
  interface    = routeros_interface_bridge.t049.name
  address_pool = "static-only"
  prefix_pool  = "static-only"
  disabled     = true
`, attrs: map[string]widenedValue{"use_radius": {"true", `"accounting"`, "accounting", "accounting"}}},
	{resource: "routeros_ipv6_neighbor_discovery", path: "/ipv6/nd", body: `
  interface = routeros_interface_bridge.t049.name
  disabled  = true
`, attrs: map[string]widenedValue{
		"advertise_dns": {"false", `"self"`, "self", "yes"},
		"hop_limit":     {"33", `"unspecified"`, "unspecified", "unspecified"},
		"mtu":           {"1400", `"unspecified"`, "unspecified", "unspecified"},
	}},
	{resource: "routeros_queue_simple", path: "/queue/simple", body: `
  name     = "t049w"
  target   = ["192.0.2.1/32"]
  disabled = true
`, attrs: map[string]widenedValue{
		"total_bucket_size": {"1", "0.25", "0.25", "0.25"},
		"total_burst_time":  {"0", `"90s"`, "1m30s", "1m30s"},
	}},
	{resource: "routeros_queue_type", path: "/queue/type", body: `
  name = "t049w"
  kind = "pcq"
`, attrs: map[string]widenedValue{
		"pcq_dst_address_mask": {"30", `"255.255.255.0"`, "24", "24"},
		"pcq_src_address_mask": {"30", `"0"`, "0", "0"},
	}},
	// A release fails to read the thresholds back (5s is not a number).
	{resource: "routeros_queue_type", label: "codel", path: "/queue/type", body: `
  name = "t049w-codel"
  kind = "codel"
`, attrs: map[string]widenedValue{"codel_ce_threshold": {"", `"5000us"`, "5ms", "5ms"}}},
	{resource: "routeros_queue_type", label: "fq_codel", path: "/queue/type", body: `
  name         = "t049w-fq-codel"
  kind         = "fq-codel"
  fq_codel_ecn = true
`, attrs: map[string]widenedValue{"fq_codel_ce_threshold": {"", `"5"`, "5s", "5s"}}},
}

// testAccWidenedConfig has the items with each attribute as value gives it, or
// without it for "".
func testAccWidenedConfig(items []widenedItem, value func(widenedValue) string) string {
	var b strings.Builder
	b.WriteString(providerConfig + testAccWidenedBase)
	for _, item := range items {
		fmt.Fprintf(&b, "\nresource %q %q {%s", item.resource, cmp.Or(item.label, "t049"), item.body)
		for _, k := range slices.Sorted(maps.Keys(item.attrs)) {
			if v := value(item.attrs[k]); v != "" {
				fmt.Fprintf(&b, "  %s = %s\n", k, v)
			}
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// testCheckWidened checks what the router has for each attribute.
func testCheckWidened(items []widenedItem, want func(widenedValue) string) resource.TestCheckFunc {
	var checks []resource.TestCheckFunc
	for _, item := range items {
		for k, v := range item.attrs {
			checks = append(checks, testCheckRouterItemAttr(item.address(), item.path, SnakeToKebab(k), want(v)))
		}
	}
	return resource.ComposeAggregateTestCheckFunc(checks...)
}

// widenedItemsHere are the items the router of the test can have.
func widenedItemsHere() []widenedItem {
	return slices.DeleteFunc(slices.Clone(widenedItems), func(item widenedItem) bool {
		return item.hardware != "" && !testHasHardware(item.hardware)
	})
}

// The number or the bool of an old configuration, then a word, a range or a
// time, then without the attribute: the plan after each apply is empty
// (resource.Test checks it).
func TestAccWidenedAttributes(t *testing.T) {
	items := widenedItemsHere()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/hotspot/user", "routeros_ip_hotspot_user"),
				Steps: []resource.TestStep{
					{Config: testAccWidenedConfig(items, func(v widenedValue) string { return v.number })},
					{
						Config: testAccWidenedConfig(items, func(v widenedValue) string { return v.word }),
						Check:  testCheckWidened(items, func(v widenedValue) string { return v.router }),
					},
					{
						Config: testAccWidenedConfig(items, func(v widenedValue) string {
							if v.leftOut == "-" { // required
								return v.word
							}
							return ""
						}),
						Check: testCheckWidened(items, func(v widenedValue) string {
							if v.leftOut == "-" {
								return v.router
							}
							return v.leftOut
						}),
					},
				},
			})
		})
	}
}

// The items a release made, in whose state the attributes are numbers and
// bools: the same configuration plans no change, and another value applies.
func TestAccWidenedAttributesUpgrade(t *testing.T) {
	// The provider under test takes the Registry address of the release, so
	// that it owns the resources the release created.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	items := widenedItemsHere()
	number := testAccWidenedConfig(items, func(v widenedValue) string { return v.number })
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				CheckDestroy: testCheckResourceDestroy("/ip/hotspot/user", "routeros_ip_hotspot_user"),
				Steps: []resource.TestStep{
					{
						ExternalProviders: map[string]resource.ExternalProvider{
							"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
						},
						Config: number,
					},
					testAccStepNoChange(number),
					{
						ProtoV5ProviderFactories: testAccProviderFactories,
						Config:                   testAccWidenedConfig(items, func(v widenedValue) string { return v.word }),
						Check:                    testCheckWidened(items, func(v widenedValue) string { return v.router }),
					},
				},
			})
		})
	}
}

// testOwnOvpnServer lets the test have the OpenVPN server called name: it is
// removed at the end, as destroy leaves it on the router. The settings of every
// other server have to be then as they were before; one is added, so that there
// is always one. What a run that was stopped left behind goes first.
func testOwnOvpnServer(t *testing.T, name string) {
	const path = "/interface/ovpn-server/server"
	other := name + "-other"
	// The settings, without what RouterOS reports of a server in use.
	settings := map[string]bool{Id.String(): true, KeyDisabled: true}
	for attr, s := range ResourceOpenVPNServer().Schema {
		settings[SnakeToKebab(attr)] = s.Optional || s.Required
	}
	servers := func(c Client) (map[string]MikrotikItem, error) {
		items, err := ReadItems(nil, path, c)
		if err != nil {
			return nil, err
		}
		byName := map[string]MikrotikItem{}
		for _, item := range *items {
			maps.DeleteFunc(item, func(k, _ string) bool { return !settings[k] })
			byName[item[KeyName]] = item
		}
		return byName, nil
	}
	// remove deletes the servers of the test and returns what there was.
	remove := func() map[string]MikrotikItem {
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Errorf("removing the OpenVPN servers of the test: %v", err)
			return nil
		}
		defer closeClient()
		found, err := servers(c)
		if err != nil {
			t.Errorf("removing the OpenVPN servers of the test: %v", err)
			return nil
		}
		for _, n := range []string{name, other} {
			if item, ok := found[n]; ok {
				if err := DeleteItem(&ItemId{Id, item.GetID(Id)}, path, c); err != nil {
					t.Errorf("removing the OpenVPN server %s: %v", n, err)
				}
			}
		}
		return found
	}
	remove()
	if t.Failed() {
		t.FailNow()
	}
	var before map[string]MikrotikItem
	t.Cleanup(func() {
		after := remove()
		if before == nil || after == nil {
			return // reported already
		}
		delete(after, name)
		if !maps.EqualFunc(before, after, maps.Equal[MikrotikItem, MikrotikItem]) {
			t.Errorf("the test changed OpenVPN servers that are not its own: %v, before %v", after, before)
		}
	})
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	if _, err := CreateItem(t.Context(), MikrotikItem{"name": other, "tls-version": "only-1.2", "port": "11942",
		"disabled": "yes"}, path, c); err != nil {
		t.Fatal(err)
	}
	if before, err = servers(c); err != nil {
		t.Fatal(err)
	}
}

// The servers of the router. The settings of L2TP and SSTP get their old values
// back, with those the provider has a default for. OpenVPN has a list of
// servers: the test has its own.
func TestAccWidenedServers(t *testing.T) {
	config := func(ipsec, pfs, netmask string) string {
		return fmt.Sprintf(`%s
resource "routeros_interface_l2tp_server" "t049" {
  enabled      = false
  ipsec_secret = "t049"
  %s
}

resource "routeros_interface_sstp_server" "t049" {
  enabled = false
  %s
}

resource "routeros_ovpn_server" "t049" {
  name    = "t049w"
  enabled = false
  port    = 11941
  %s
}
`, providerConfig, ipsec, pfs, netmask)
	}
	check := func(ipsec, pfs, netmask string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			testCheckRouterItemAttr("routeros_interface_l2tp_server.t049", "/interface/l2tp-server/server", "use-ipsec", ipsec),
			testCheckRouterItemAttr("routeros_interface_sstp_server.t049", "/interface/sstp-server/server", "pfs", pfs),
			resource.TestCheckResourceAttr("routeros_ovpn_server.t049", "netmask", netmask),
		)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					testRestoreItem(t, "/interface/l2tp-server/server", nil, "use-ipsec", "ipsec-secret", "enabled", "keepalive-timeout")
					testRestoreItem(t, "/interface/sstp-server/server", nil, "pfs", "enabled", "keepalive-timeout")
					testOwnOvpnServer(t, "t049w")
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("use_ipsec = true", "pfs = true", "netmask = 25"), Check: check("yes", "yes", "25")},
					{Config: config(`use_ipsec = "yes"`, `pfs = "yes"`, `netmask = "255.255.255.128"`), PlanOnly: true},
					{Config: config(`use_ipsec = "required"`, `pfs = "required"`, `netmask = "255.255.0.0"`)},
					{Config: config("", "", ""), Check: check("required", "required", "24")},
				},
			})
		})
	}
}

// Values that somebody sets back to the ones RouterOS hides, or calls
// unspecified: an update of something else does not send the old ones again, and
// with the old ones in the configuration the plan shows the change.
func TestAccWidenedSetBackOutside(t *testing.T) {
	config := func(values bool, comment string) string {
		attrs := func(s string) string {
			if !values {
				s = ""
			}
			return fmt.Sprintf("%s  comment = %q\n", s, comment)
		}
		return providerConfig + testAccWidenedBase + fmt.Sprintf(`
resource "routeros_ipv6_neighbor_discovery" "t049" {
  interface = routeros_interface_bridge.t049.name
  disabled  = true
  # times
%s}

resource "routeros_ip_dhcp_server" "t049" {
  name      = "t049w"
  interface = routeros_interface_bridge.t049.name
  disabled  = true
%s}

resource "routeros_ip_hotspot_user" "t049" {
  name     = "t049w"
  disabled = true
%s}

resource "routeros_queue_simple" "t049" {
  name     = "t049w"
  target   = ["192.0.2.1/32"]
  disabled = true
%s}
`, attrs("  mtu = 1400\n  hop_limit = 33\n  reachable_time = \"5s\"\n  retransmit_interval = \"6s\"\n"), attrs("  client_mac_limit = 5\n"),
			attrs("  address = \"192.0.2.5\"\n  mac_address = \"02:00:00:00:01:0A\"\n  limit_uptime = \"1h\"\n"),
			attrs("  total_burst_time = \"5s\"\n"))
	}
	times := func(config, reachable, retransmit string) string {
		return strings.Replace(config, "# times", fmt.Sprintf("reachable_time = %q\n  retransmit_interval = %q", reachable, retransmit), 1)
	}
	items := []struct {
		resource, path, find string
		set, back            MikrotikItem // the values of the configuration, and set back
	}{
		{"routeros_ipv6_neighbor_discovery", "/ipv6/nd", "interface=t049w",
			MikrotikItem{"mtu": "1400", "hop-limit": "33", "reachable-time": "5s", "retransmit-interval": "6s"},
			MikrotikItem{"mtu": "unspecified", "hop-limit": "unspecified", "reachable-time": "unspecified",
				"retransmit-interval": "unspecified"}},
		{"routeros_ip_dhcp_server", "/ip/dhcp-server", "name=t049w",
			MikrotikItem{"client-mac-limit": "5"}, MikrotikItem{"client-mac-limit": "unlimited"}},
		{"routeros_ip_hotspot_user", "/ip/hotspot/user", "name=t049w",
			MikrotikItem{"address": "192.0.2.5", "mac-address": "02:00:00:00:01:0A", "limit-uptime": "1h"},
			MikrotikItem{"address": "0.0.0.0", "mac-address": "00:00:00:00:00:00", "limit-uptime": "0s"}},
		{"routeros_queue_simple", "/queue/simple", "name=t049w",
			MikrotikItem{"total-burst-time": "5s"}, MikrotikItem{"total-burst-time": "0s"}},
	}
	setBack := func(t *testing.T) func() {
		return func() {
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			defer closeClient()
			for _, i := range items {
				item, err := testReadItem(i.path, []string{i.find})
				if err == nil {
					_, err = UpdateItem(&ItemId{Type: Id, Value: item.GetID(Id)}, i.path, i.back, c)
				}
				if err != nil {
					t.Fatalf("%s: %v", i.path, err)
				}
			}
		}
	}
	// RouterOS shows a value that was set back as unspecified, or not at all.
	check := func(set bool) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for _, i := range items {
			for k, v := range i.set {
				if !set {
					if v = ""; i.back[k] == "unspecified" {
						v = i.back[k]
					}
				}
				checks = append(checks, testCheckRouterItemAttr(i.resource+".t049", i.path, k, v))
			}
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/hotspot/user", "routeros_ip_hotspot_user"),
				Steps: []resource.TestStep{
					{Config: config(true, "a"), Check: check(true)},
					{PreConfig: setBack(t), Config: config(false, "b"), Check: check(false)},
					// RouterOS calls 0s unspecified.
					{Config: times(config(false, "b"), "0s", "unspecified"), PlanOnly: true},
					{Config: times(config(false, "b"), "", ""), PlanOnly: true},
					{Config: times(config(false, "b"), "5s", "6s")},
					{Config: times(config(false, "b"), "", ""), Check: check(false)},
					{Config: config(true, "b"), Check: check(true)},
					{PreConfig: setBack(t), Config: config(true, "b"), PlanOnly: true, ExpectNonEmptyPlan: true},
					{Config: config(true, "b"), Check: check(true)},
				},
			})
		})
	}
}
