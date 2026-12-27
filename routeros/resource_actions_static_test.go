package routeros

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// staticTestClient answers every read with items and keeps the writes.
type staticTestClient struct {
	transport TransportType
	items     []MikrotikItem
	writes    []staticTestWrite
	fail      error // of every write
	gone      bool  // the items, once something was written
	failRead  error // of every read, once something was written
}

type staticTestWrite struct {
	method crudMethod
	path   string
	item   MikrotikItem
}

func (c *staticTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *staticTestClient) GetTransport() TransportType  { return c.transport }
func (c *staticTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudRead {
		if c.failRead != nil && len(c.writes) > 0 {
			return c.failRead
		}
		if c.gone && len(c.writes) > 0 {
			return nil
		}
		switch res := result.(type) {
		case *[]MikrotikItem:
			*res = append([]MikrotikItem{}, c.items...)
		case *MikrotikItem: // the settings of a menu
			*res = c.items[0]
		}
		return nil
	}
	c.writes = append(c.writes, staticTestWrite{method, url.Path, item})
	if res, ok := result.(*MikrotikItem); ok && method == crudCreate && c.fail == nil && len(c.items) > 0 {
		*res = maps.Clone(c.items[0]) // the new item, with its ID
	}
	return c.fail
}

func staticTestSetVersion(t *testing.T) {
	prev := RouterOSVersion
	RouterOSVersion = "7.25.3"
	t.Cleanup(func() { RouterOSVersion = prev })
}

// staticTestConfig is a configuration with the given values and the rest unset.
func staticTestConfig(r *schema.Resource, values map[string]cty.Value) cty.Value {
	config := map[string]cty.Value{}
	for name, ty := range r.CoreConfigSchema().ImpliedType().AttributeTypes() {
		config[name] = cty.NullVal(ty)
		if v, ok := values[name]; ok {
			config[name] = v
		}
	}
	return cty.ObjectVal(config)
}

// staticTestApply plans and applies a configuration.
func staticTestApply(t *testing.T, r *schema.Resource, attributes map[string]string, values map[string]cty.Value,
	c *staticTestClient) (*terraform.InstanceState, diag.Diagnostics) {
	t.Helper()
	return staticTestApplyTo(t, r, &terraform.InstanceState{ID: "*1", Attributes: attributes}, values, c)
}

// staticTestApplyTo does so for a state, which has no ID before a create, and with any client.
func staticTestApplyTo(t *testing.T, r *schema.Resource, state *terraform.InstanceState, values map[string]cty.Value,
	c Client) (*terraform.InstanceState, diag.Diagnostics) {
	t.Helper()
	diff, err := staticTestDiff(r, state, values)
	if err != nil || diff == nil {
		t.Fatalf("diff %v, error %v", diff, err)
	}
	diff.RawConfig = staticTestConfig(r, values)
	return r.Apply(context.Background(), state, diff, c)
}

// staticTestDiff plans as the SDK does for Terraform: the configuration goes
// along with the state and with the plan.
func staticTestDiff(r *schema.Resource, state *terraform.InstanceState, values map[string]cty.Value) (*terraform.InstanceDiff, error) {
	config := staticTestConfig(r, values)
	state.RawConfig = config
	return r.SimpleDiff(context.Background(), state, terraform.NewResourceConfigShimmed(config, r.CoreConfigSchema()), nil)
}

// A value unset on the router outside Terraform leaves the state, and the plan
// sets it again. A read that finds nothing changed plans nothing.
func TestReadAnew(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceRoutingOspfInterface()
	prior := map[string]string{"id": "*1", "area": "a", "auth": "sha256", "auth_key": "key", "passive": "true",
		"auth_id": "7", "comment": "c", "cost": "20", "dr": "192.0.2.1", "state": "dr"}
	config := map[string]cty.Value{"area": cty.StringVal("a"), "auth": cty.StringVal("sha256"),
		"auth_key": cty.StringVal("key"), "auth_id": cty.NumberIntVal(7), "comment": cty.StringVal("c"),
		"passive": cty.True}
	full := MikrotikItem{".id": "*1", "area": "a", "auth": "sha256", "auth-key": "key", "auth-id": "7", "comment": "c",
		"passive": "", "cost": "20", "dr": "192.0.2.1", "state": "dr"}

	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		for _, tc := range []struct{ missing, attribute, want string }{
			{"", "", ""},
			{"auth", "auth", ""},
			{"auth-key", "auth_key", ""},
			{"auth-id", "auth_id", "0"},
			{"comment", "comment", ""},
			{"passive", "passive", "false"},
			{"dr", "dr", ""},
			{"state", "state", ""},
		} {
			t.Run(fmt.Sprintf("%v/%s", transport, tc.missing), func(t *testing.T) {
				item := MikrotikItem{}
				for k, v := range full {
					if k != tc.missing {
						item[k] = v
					}
				}
				d := r.Data(&terraform.InstanceState{ID: "*1", Attributes: prior})
				c := &staticTestClient{transport: transport, items: []MikrotikItem{item}}
				if diags := r.ReadContext(context.Background(), d, c); len(diags) != 0 {
					t.Fatal(diags)
				}
				state := d.State()
				for name, want := range prior {
					if name == tc.attribute {
						want = tc.want
					}
					if got := state.Attributes[name]; got != want {
						t.Errorf("%s = %q in the state, want %q", name, got, want)
					}
				}
				diff, err := staticTestDiff(r, state, config)
				if err != nil {
					t.Fatal(err)
				}
				_, configured := config[tc.attribute]
				if planned := diff != nil && !diff.Empty(); planned != configured {
					t.Errorf("planned a change: %v, want %v (%v)", planned, configured, diff)
				}
			})
		}
	}
}

// The same for values only some RouterOS menus leave out.
func TestReadAnewInterfaces(t *testing.T) {
	staticTestSetVersion(t)
	for _, tc := range []struct {
		resource                *schema.Resource
		attribute, value, unset string
	}{
		{ResourceInterfaceL2tpEther(), "unmanaged_mode", "true", "false"},
		{ResourceInterfaceIpipv6(), "keepalive", "10s,10", ""},
		{ResourceInterfaceBridgeHost(), "on_interface", "ether3", ""},
		{ResourceInterfaceBridgePortMstOverride(), "internal_path_cost", "100", "0"},
		{ResourceInterfaceBridgeMsti(), "comment", "t028", ""},
		{ResourceInterfaceIpipv6(), "ipsec_secret", "key", ""},
	} {
		d := tc.resource.Data(&terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
			tc.attribute: tc.value}})
		c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{{".id": "*1"}}}
		if diags := tc.resource.ReadContext(context.Background(), d, c); len(diags) != 0 {
			t.Fatal(diags)
		}
		if got := d.State().Attributes[tc.attribute]; got != tc.unset {
			t.Errorf("%s = %q in the state, want %q", tc.attribute, got, tc.unset)
		}
	}
}

func TestImportStatic(t *testing.T) {
	static := MikrotikItem{".id": "*1", "address": "192.0.2.1", "dynamic": "false"}
	unmarked := MikrotikItem{".id": "*2", "address": "192.0.2.1"}
	dynamic := MikrotikItem{".id": "*3", "address": "192.0.2.1", "dynamic": "true"}
	helper := MikrotikItem{".id": "*4", "name": "sip"}

	for _, tc := range []struct {
		resource  *schema.Resource
		id        string
		items     []MikrotikItem
		want, err string
	}{
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{static}, "*1", ""},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{unmarked}, "*2", ""},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{dynamic, static}, "*1", ""},
		{ResourceIpArp(), "*1", []MikrotikItem{static}, "*1", ""},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceIpArp(), "*3", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{static, unmarked}, "", "2 /ip/arp items"},
		{ResourceIpArp(), "address=192.0.2.1", nil, "", "no /ip/arp item"},
		{ResourceIpArp(), "192.0.2.1", []MikrotikItem{static}, "", "field=value"},
		// The bridge learns the address of a host on one port while another has a static entry for it.
		{ResourceInterfaceBridgeHost(), "mac-address=02:00:00:00:00:20", []MikrotikItem{dynamic, static}, "*1", ""},
		{ResourceInterfaceBridgeHost(), "mac-address=02:00:00:00:00:20", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceInterfaceBridgeMsti(), "identifier=1", []MikrotikItem{dynamic, static}, "*1", ""},
		{ResourceInterfaceBridgeMsti(), "*3", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceInterfaceBridgePortMstOverride(), "interface=ether3", []MikrotikItem{dynamic, static}, "*1", ""},
		{ResourceInterfaceBridgePortMstOverride(), "*3", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceInterfaceL2tpEther(), "*3", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceIpFirewallServicePort(), "sip", []MikrotikItem{helper}, "sip", ""},
		{ResourceIpFirewallServicePort(), "*4", []MikrotikItem{helper}, "sip", ""},
	} {
		d := tc.resource.Data(&terraform.InstanceState{ID: tc.id})
		res, err := tc.resource.Importer.StateContext(context.Background(), d,
			&staticTestClient{transport: TransportREST, items: tc.items})
		switch {
		case tc.err != "":
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: error %v, want %q", tc.id, err, tc.err)
			}
		case err != nil:
			t.Errorf("%s: %v", tc.id, err)
		case res[0].Id() != tc.want:
			t.Errorf("%s: ID %q, want %q", tc.id, res[0].Id(), tc.want)
		}
	}
}

// The settings of a menu are no items: the documented import "." asks for none.
func TestImportSettings(t *testing.T) {
	staticTestSetVersion(t)
	for path, r := range map[string]*schema.Resource{
		"ip.tftp.settings":               ResourceIpTFTPSettings(),
		"ip.neighbor.discovery-settings": ResourceIpNeighborDiscoverySettings(),
		"interface.wireless.cap":         ResourceInterfaceWirelessCap(),
	} {
		c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{{}}}
		d := r.Data(nil)
		d.SetId(".")
		res, err := r.Importer.StateContext(context.Background(), d, c)
		if err != nil || len(res) != 1 {
			t.Errorf("%s: %v, %v", path, res, err)
			continue
		}
		if diags := r.ReadContext(context.Background(), res[0], c); diags.HasError() || res[0].Id() != path {
			t.Errorf("%s: read after the import: %v, ID %q", path, diags, res[0].Id())
		}
	}
}

// queryTestClient keeps the queries of the reads.
type queryTestClient struct {
	staticTestClient
	queries []string
}

func (c *queryTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	c.queries = append(c.queries, url.Query...)
	return c.staticTestClient.SendRequest(method, url, item, result)
}

// An import by an attribute asks for the field the RouterOS version has.
func TestImportByRenamedField(t *testing.T) {
	staticTestSetVersion(t)
	for _, tt := range []struct {
		version, id, want string
		resource          *schema.Resource
	}{
		{"7.25.3", "name=a", "list=a", ResourceContainerEnvs()},
		{"7.25.3", "a", "list=a", ResourceContainerEnvs()},
		{"7.19.4", "name=a", "name=a", ResourceContainerEnvs()},
		{"7.25.3", "name=a", "list=a", ResourceContainerMounts()},
		{"7.25.3", "key=a", "key=a", ResourceContainerEnvs()},
		{"7.25.3", "vtep_vrf=a", "vtep-vrf=a", ResourceInterfaceVxlan()},
		{"7.25.3", "vrf=a", "vtep-vrf=a", ResourceInterfaceVxlan()},
		{"7.25.3", "name=a", "name=a", ResourceInterfaceVxlan()},
	} {
		RouterOSVersion = tt.version
		c := &queryTestClient{staticTestClient: staticTestClient{transport: TransportREST,
			items: []MikrotikItem{{".id": "*1", "name": "a", "list": "a"}}}}
		d := tt.resource.Data(nil)
		d.SetId(tt.id)
		_, err := tt.resource.Importer.StateContext(context.Background(), d, c)
		if err != nil || d.Id() != "*1" || strings.Join(c.queries, "&") != tt.want {
			t.Errorf("RouterOS %s, import of %s: asked for %v, got %s, %v, want %s", tt.version, tt.id, c.queries, d.Id(), err, tt.want)
		}
	}
}

// An update reads again: what RouterOS no longer reports is not kept.
func TestUpdateReadsAnew(t *testing.T) {
	staticTestSetVersion(t)
	key := strings.Repeat("0a", 32)
	secrets := cty.ListVal([]cty.Value{cty.StringVal("a")})
	for _, tc := range []struct {
		name      string
		resource  *schema.Resource
		state     map[string]string
		config    map[string]cty.Value
		reply     MikrotikItem
		attribute string
	}{
		{"current_defaults", ResourceSystemCertificateSettings(),
			map[string]string{"builtin_trust_store.#": "1", "builtin_trust_store.0": "default",
				"current_defaults.#": "1", "current_defaults.0": "fetch"},
			map[string]cty.Value{"builtin_trust_store": cty.SetVal([]cty.Value{cty.StringVal("dns")})},
			MikrotikItem{"builtin-trust-store": "dns", "crl-use": "false"}, "current_defaults.#"},
		{"trust store changed on the router", ResourceSystemCertificateSettings(),
			map[string]string{"builtin_trust_store.#": "1", "builtin_trust_store.0": "default", "crl_store": "ram",
				"current_defaults.#": "1", "current_defaults.0": "fetch"},
			map[string]cty.Value{"crl_store": cty.StringVal("system")},
			MikrotikItem{"builtin-trust-store": "dns", "crl-store": "system"}, "current_defaults.#"},
		{"dr", ResourceRoutingOspfInterface(),
			map[string]string{"area": "a", "cost": "20", "dr": "192.0.2.1"},
			map[string]cty.Value{"area": cty.StringVal("a"), "cost": cty.NumberIntVal(30)},
			MikrotikItem{".id": "*1", "area": "a", "cost": "30"}, "dr"},
		{"use_bfd", ResourceRoutingOspfInterface(),
			map[string]string{"area": "a", "cost": "20", "use_bfd": "true"},
			map[string]cty.Value{"area": cty.StringVal("a"), "cost": cty.NumberIntVal(30), "use_bfd": cty.True},
			MikrotikItem{".id": "*1", "area": "a", "cost": "30"}, "use_bfd"},
		{"arp", ResourceIpArp(),
			map[string]string{"address": "192.0.2.1", "interface": "ether2", "status": "permanent"},
			map[string]cty.Value{"address": cty.StringVal("192.0.2.1"), "interface": cty.StringVal("ether3")},
			MikrotikItem{".id": "*1", "address": "192.0.2.1", "interface": "ether3"}, "status"},
		{"keymat", ResourceSystemKeymatProvider(),
			map[string]string{"name": "k", "type": "hkdf", "hkdf_secret": key, "key_size": "128"},
			map[string]cty.Value{"name": cty.StringVal("k"), "type": cty.StringVal("hkdf"),
				"hkdf_secret": cty.StringVal(key), "key_size": cty.NumberIntVal(256)},
			MikrotikItem{".id": "*1", "name": "k", "type": "hkdf", "key-size": "256"}, "hkdf_secret"},
		{"service port", ResourceIpFirewallServicePort(),
			map[string]string{"name": "sip", "sip_timeout": "1h", "ports.#": "1", "ports.5060": "5060"},
			map[string]cty.Value{"name": cty.StringVal("sip"), "sip_timeout": cty.StringVal("30m")},
			MikrotikItem{".id": "*5", "name": "sip", "sip-timeout": "30m"}, "ports.#"},
		{"romon", ResourceToolRomon(),
			map[string]string{"enabled": "false", "secrets.#": "1", "secrets.0": "a"},
			map[string]cty.Value{"enabled": cty.True, "secrets": secrets}, MikrotikItem{"enabled": "true"}, "secrets.#"},
		{"romon port", ResourceToolRomonPort(),
			map[string]string{"interface": "ether2", "cost": "100", "secrets.#": "1", "secrets.0": "a"},
			map[string]cty.Value{"interface": cty.StringVal("ether2"), "cost": cty.NumberIntVal(200), "secrets": secrets},
			MikrotikItem{".id": "*1", "interface": "ether2", "cost": "200"}, "secrets.#"},
		{"romon all", ResourceToolRomonPort(),
			map[string]string{"interface": "all", "cost": "100", "secrets.#": "1", "secrets.0": "a"},
			map[string]cty.Value{"interface": cty.StringVal("all"), "cost": cty.NumberIntVal(200), "secrets": secrets},
			MikrotikItem{".id": "*1", "interface": "all", "cost": "200"}, "secrets.#"},
		{"ipipv6", ResourceInterfaceIpipv6(),
			map[string]string{"name": "t", "remote_address": "2001:db8::1", "ipsec_secret": "key"},
			map[string]cty.Value{"name": cty.StringVal("t"), "remote_address": cty.StringVal("2001:db8::2"),
				"ipsec_secret": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "name": "t", "remote-address": "2001:db8::2"}, "ipsec_secret"},
		{"l2tp-ether", ResourceInterfaceL2tpEther(),
			map[string]string{"name": "t", "circuit_id": "c", "ipsec_secret": "key"},
			map[string]cty.Value{"name": cty.StringVal("t"), "circuit_id": cty.StringVal("d"),
				"ipsec_secret": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "name": "t", "circuit-id": "d"}, "ipsec_secret"},
		{"msti", ResourceInterfaceBridgeMsti(),
			map[string]string{"bridge": "b", "identifier": "1", "vlan_mapping.#": "1", "vlan_mapping.0": "10", "comment": "c"},
			map[string]cty.Value{"bridge": cty.StringVal("b"), "identifier": cty.NumberIntVal(1),
				"vlan_mapping": cty.SetVal([]cty.Value{cty.StringVal("20")}), "comment": cty.StringVal("c")},
			MikrotikItem{".id": "*1", "bridge": "b", "identifier": "1", "vlan-mapping": "20"}, "comment"},
		{"mst override", ResourceInterfaceBridgePortMstOverride(),
			map[string]string{"interface": "ether2", "identifier": "1", "internal_path_cost": "10", "priority": "0x80"},
			map[string]cty.Value{"interface": cty.StringVal("ether2"), "identifier": cty.NumberIntVal(1),
				"internal_path_cost": cty.NumberIntVal(10), "priority": cty.StringVal("0x90")},
			MikrotikItem{".id": "*1", "interface": "ether2", "identifier": "1", "priority": "0x90"}, "internal_path_cost"},
		{"bridge host vid", ResourceInterfaceBridgeHost(),
			map[string]string{"bridge": "b", "interface": "ether2", "mac_address": "02:00:00:00:00:01", "vid": "10"},
			map[string]cty.Value{"bridge": cty.StringVal("b"), "interface": cty.StringVal("ether3"),
				"mac_address": cty.StringVal("02:00:00:00:00:01"), "vid": cty.NumberIntVal(10)},
			MikrotikItem{".id": "*1", "bridge": "b", "interface": "ether3", "mac-address": "02:00:00:00:00:01"}, "vid"},
		{"bridge host", ResourceInterfaceBridgeHost(),
			map[string]string{"bridge": "b", "interface": "ether2", "mac_address": "02:00:00:00:00:01", "on_interface": "ether2"},
			map[string]cty.Value{"bridge": cty.StringVal("b"), "interface": cty.StringVal("ether3"),
				"mac_address": cty.StringVal("02:00:00:00:00:01")},
			MikrotikItem{".id": "*1", "bridge": "b", "interface": "ether3", "mac-address": "02:00:00:00:00:01"}, "on_interface"},
	} {
		for _, transport := range []TransportType{TransportAPI, TransportREST} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, transport), func(t *testing.T) {
				c := &staticTestClient{transport: transport, items: []MikrotikItem{tc.reply}}
				after, diags := staticTestApply(t, tc.resource, tc.state, tc.config, c)
				if diags.HasError() {
					t.Fatal(diags)
				}
				if len(c.writes) != 1 {
					t.Errorf("want one write, got %v", c.writes)
				}
				if got := after.Attributes[tc.attribute]; got != "" && got != "0" && got != "false" {
					t.Errorf("%s = %q in the state after the update", tc.attribute, got)
				}

				// Removed by someone else right after the write. The settings of a menu are always there.
				if _, item := tc.reply[".id"]; !item {
					return
				}
				c = &staticTestClient{transport: transport, items: []MikrotikItem{tc.reply}, gone: true}
				after, diags = staticTestApply(t, tc.resource, tc.state, tc.config, c)
				if diags.HasError() || after != nil && after.ID != "" {
					t.Errorf("gone after the write: state %v, %v", after, diags)
				}
			})
		}
	}
}

// RouterOS reports current-defaults only with the trust store default, so a
// change of the trust store makes them unknown, and nothing else does.
func TestCurrentDefaultsPlan(t *testing.T) {
	r := ResourceSystemCertificateSettings()
	for _, tc := range []struct {
		store, crlStore string
		unknown         bool
	}{{"dns", "ram", true}, {"default", "system", false}} {
		state := &terraform.InstanceState{ID: "x", Attributes: map[string]string{"builtin_trust_store.#": "1",
			"builtin_trust_store.0": "default", "crl_store": "ram", "current_defaults.#": "1", "current_defaults.0": "fetch"}}
		diff, err := staticTestDiff(r, state, map[string]cty.Value{"crl_store": cty.StringVal(tc.crlStore),
			"builtin_trust_store": cty.SetVal([]cty.Value{cty.StringVal(tc.store)})})
		if err != nil || diff == nil {
			t.Fatalf("%s: diff %v, error %v", tc.store, diff, err)
		}
		attr := diff.Attributes["current_defaults.#"]
		if unknown := attr != nil && attr.NewComputed; unknown != tc.unknown {
			t.Errorf("%s: known after apply %v, want %v (%v)", tc.store, unknown, tc.unknown, diff)
		}
	}
}

// RouterOS reports asterisks for a secret to a user without the policy
// "sensitive": the state keeps the secret, and the plan shows no change.
func TestHiddenSecrets(t *testing.T) {
	staticTestSetVersion(t)
	resources := Provider().ResourcesMap
	key := strings.Repeat("0a", 32)
	for _, tc := range []struct {
		name     string
		resource *schema.Resource
		config   map[string]cty.Value
		reply    MikrotikItem
		secret   string
		want     map[string]string
	}{
		{"string", resources["routeros_routing_ospf_interface"],
			map[string]cty.Value{"area": cty.StringVal("a"), "auth_key": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "area": "a", "auth-key": hiddenSecret}, "auth_key",
			map[string]string{"auth_key": "key"}},
		{"list", resources["routeros_tool_romon"],
			map[string]cty.Value{"secrets": cty.ListVal([]cty.Value{cty.StringVal("a"), cty.StringVal("b")})},
			MikrotikItem{"enabled": "false", "secrets": hiddenSecret}, "secrets",
			map[string]string{"secrets.#": "2", "secrets.0": "a", "secrets.1": "b"}},
		{"keymat", resources["routeros_system_keymat_provider"],
			map[string]cty.Value{"name": cty.StringVal("k"), "type": cty.StringVal("hkdf"), "hkdf_secret": cty.StringVal(key)},
			MikrotikItem{".id": "*1", "name": "k", "type": "hkdf", "hkdf-secret": hiddenSecret}, "hkdf_secret",
			map[string]string{"hkdf_secret": key}},
		{"ipipv6", resources["routeros_interface_ipipv6"],
			map[string]cty.Value{"name": cty.StringVal("t"), "remote_address": cty.StringVal("2001:db8::1"),
				"ipsec_secret": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "name": "t", "remote-address": "2001:db8::1", "ipsec-secret": hiddenSecret},
			"ipsec_secret", map[string]string{"ipsec_secret": "key"}},
		{"l2tp_ether", resources["routeros_interface_l2tp_ether"],
			map[string]cty.Value{"name": cty.StringVal("t"), "circuit_id": cty.StringVal("c"), "ipsec_secret": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "name": "t", "circuit-id": "c", "ipsec-secret": hiddenSecret},
			"ipsec_secret", map[string]string{"ipsec_secret": "key"}},
		{"port", resources["routeros_tool_romon_port"],
			map[string]cty.Value{"interface": cty.StringVal("ether2"),
				"secrets": cty.ListVal([]cty.Value{cty.StringVal("a"), cty.StringVal("b")})},
			MikrotikItem{".id": "*1", "interface": "ether2", "secrets": hiddenSecret}, "secrets",
			map[string]string{"secrets.#": "2", "secrets.0": "a", "secrets.1": "b"}},
		{"all ports", resources["routeros_tool_romon_port"],
			map[string]cty.Value{"interface": cty.StringVal("all"), "secrets": cty.ListVal([]cty.Value{cty.StringVal("a")})},
			MikrotikItem{".id": "*1", "interface": "all", "secrets": hiddenSecret}, "secrets",
			map[string]string{"secrets.#": "1", "secrets.0": "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			r, c := tc.resource, &staticTestClient{transport: TransportREST, items: []MikrotikItem{tc.reply}}
			prior := map[string]string{"id": "*1"}
			for k, v := range tc.config {
				if k != tc.secret {
					prior[k] = v.AsString()
				}
			}
			state, diags := staticTestApply(t, r, prior, tc.config, c)
			if diags.HasError() {
				t.Fatal(diags)
			}
			check := func(when string) {
				t.Helper()
				for k, want := range tc.want {
					if got := state.Attributes[k]; got != want {
						t.Errorf("%s: %s = %q, want %q", when, k, got, want)
					}
				}
			}
			check("update")
			d := r.Data(state)
			if diags := r.ReadContext(ctx, d, c); len(diags) != 0 {
				t.Fatal(diags)
			}
			state = d.State()
			check("refresh")
			if diff, err := staticTestDiff(r, state, tc.config); err != nil || diff != nil && !diff.Empty() {
				t.Errorf("planned %v, error %v", diff, err)
			}

			// RouterOS refuses another secret: the state keeps the old one, and the plan the change.
			other := cty.StringVal(strings.Repeat("0b", 32))
			if tc.config[tc.secret].Type().IsListType() {
				other = cty.ListVal([]cty.Value{other})
			}
			changed := map[string]cty.Value{tc.secret: other}
			for k, v := range tc.config {
				if k != tc.secret {
					changed[k] = v
				}
			}
			failing := &staticTestClient{transport: TransportREST, items: c.items, fail: errors.New("refused")}
			state, diags = staticTestApply(t, r, state.Attributes, changed, failing)
			if !diags.HasError() || len(failing.writes) != 1 {
				t.Fatalf("failed update: %v, writes %d", diags, len(failing.writes))
			}
			check("failed update")
			d = r.Data(state)
			if diags := r.ReadContext(ctx, d, c); len(diags) != 0 {
				t.Fatal(diags)
			}
			if diff, err := staticTestDiff(r, d.State(), changed); err != nil || diff == nil || diff.Empty() {
				t.Errorf("no change planned after a failed update, error %v", err)
			}

			// An import has no secret to keep, and must not take the asterisks for one.
			d = r.Data(&terraform.InstanceState{ID: "*1"})
			if diags := r.ReadContext(ctx, d, c); len(diags) != 0 {
				t.Fatal(diags)
			}
			for k, v := range d.State().Attributes {
				if v == hiddenSecret {
					t.Errorf("import: %s = %q", k, v)
				}
			}
		})
	}
}

// A secret that is no longer in the configuration is not sent with another
// change: a hidden one may be newer on the router.
func TestSecretLeftOutNotSent(t *testing.T) {
	staticTestSetVersion(t)
	resources := Provider().ResourcesMap
	key := strings.Repeat("0a", 32)
	for _, tc := range []struct {
		name          string
		resource      *schema.Resource
		state         map[string]string
		config        map[string]cty.Value
		reply         MikrotikItem
		secret, value string // in the state
	}{
		{"keymat", resources["routeros_system_keymat_provider"],
			map[string]string{"name": "k", "type": "hkdf", "hkdf_secret": key, "key_size": "128"},
			map[string]cty.Value{"name": cty.StringVal("k"), "type": cty.StringVal("hkdf"), "key_size": cty.NumberIntVal(256)},
			MikrotikItem{".id": "*1", "name": "k", "type": "hkdf", "key-size": "256"}, "hkdf_secret", key},
		{"romon port", resources["routeros_tool_romon_port"],
			map[string]string{"interface": "ether2", "cost": "100", "secrets.#": "1", "secrets.0": "a"},
			map[string]cty.Value{"interface": cty.StringVal("ether2"), "cost": cty.NumberIntVal(200)},
			MikrotikItem{".id": "*1", "interface": "ether2", "cost": "200"}, "secrets.0", "a"},
		{"ipipv6", resources["routeros_interface_ipipv6"],
			map[string]string{"name": "t", "remote_address": "2001:db8::1", "ipsec_secret": "key"},
			map[string]cty.Value{"name": cty.StringVal("t"), "remote_address": cty.StringVal("2001:db8::2")},
			MikrotikItem{".id": "*1", "name": "t", "remote-address": "2001:db8::2"}, "ipsec_secret", "key"},
		{"l2tp-ether", resources["routeros_interface_l2tp_ether"],
			map[string]string{"name": "t", "circuit_id": "c", "ipsec_secret": "key"},
			map[string]cty.Value{"name": cty.StringVal("t"), "circuit_id": cty.StringVal("d")},
			MikrotikItem{".id": "*1", "name": "t", "circuit-id": "d"}, "ipsec_secret", "key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attribute, _, _ := strings.Cut(tc.secret, ".")
			tc.reply[SnakeToKebab(attribute)] = hiddenSecret
			for _, fail := range []error{nil, errors.New("refused")} {
				c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{tc.reply}, fail: fail}
				after, diags := staticTestApply(t, tc.resource, tc.state, tc.config, c)
				if diags.HasError() != (fail != nil) || len(c.writes) != 1 {
					t.Fatalf("%v, writes %d", diags, len(c.writes))
				}
				if _, sent := c.writes[0].item[SnakeToKebab(attribute)]; sent {
					t.Errorf("sent %s", attribute)
				}
				if got := after.Attributes[tc.secret]; got != tc.value {
					t.Errorf("fail %v: %s = %q in the state, want %q", fail, tc.secret, got, tc.value)
				}
			}
		})
	}
}

// Without a secret in the configuration and in the state, an update does not
// make it "" in the state, and a hidden one plans no change.
func TestNoSecretStaysNone(t *testing.T) {
	staticTestSetVersion(t)
	resources := Provider().ResourcesMap
	r := resources["routeros_routing_ospf_interface"]
	config := map[string]cty.Value{"area": cty.StringVal("a"), "cost": cty.NumberIntVal(30)}
	for _, hidden := range []bool{false, true} {
		reply := MikrotikItem{".id": "*1", "area": "a", "cost": "30"}
		if hidden {
			reply["auth-key"] = hiddenSecret
		}
		c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{reply}}
		state, diags := staticTestApply(t, r, map[string]string{"area": "a", "cost": "20"}, config, c)
		if diags.HasError() {
			t.Fatal(diags)
		}
		if v, ok := state.Attributes["auth_key"]; v != "" || ok && !hidden {
			t.Errorf("hidden %v: auth_key = %q in the state", hidden, v)
		}
		if diff, err := staticTestDiff(r, state, config); err != nil || diff != nil && !diff.Empty() {
			t.Errorf("hidden %v: planned %v, error %v", hidden, diff, err)
		}
	}
}

// Refused ports are planned again, and no ports are no change.
func TestServicePortPorts(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceIpFirewallServicePort()
	none := MikrotikItem{".id": "*5", "name": "sip"}
	ports := func(v ...cty.Value) map[string]cty.Value {
		set := cty.SetValEmpty(cty.Number)
		if len(v) > 0 {
			set = cty.SetVal(v)
		}
		return map[string]cty.Value{"name": cty.StringVal("sip"), "ports": set}
	}
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		c := &staticTestClient{transport: transport, items: []MikrotikItem{none}, fail: errors.New("refused")}
		state, diags := staticTestApply(t, r, map[string]string{"name": "sip"}, ports(cty.NumberIntVal(5060)), c)
		if !diags.HasError() || len(c.writes) != 1 {
			t.Fatalf("%v, writes %v", diags, c.writes)
		}
		if n := state.Attributes["ports.#"]; n != "" && n != "0" {
			t.Errorf("%s refused ports in the state", n)
		}

		// Removed on the router.
		d := r.Data(&terraform.InstanceState{ID: "sip",
			Attributes: map[string]string{"name": "sip", "ports.#": "1", "ports.5060": "5060"}})
		if diags := r.ReadContext(context.Background(), d, c); len(diags) != 0 {
			t.Fatal(diags)
		}
		if diff, err := staticTestDiff(r, d.State(), ports(cty.NumberIntVal(5060))); err != nil || diff == nil || diff.Empty() {
			t.Errorf("no change planned for removed ports, error %v", err)
		}
		if diff, err := staticTestDiff(r, d.State(), ports()); err != nil || diff != nil && !diff.Empty() {
			t.Errorf("no ports: planned %v, error %v", diff, err)
		}
	}
}

// Creating the resource changes the helper that is there, by its RouterOS ID.
// It fails for one RouterOS does not have, or when RouterOS refuses the change.
func TestServicePortCreate(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceIpFirewallServicePort()
	create := func(c *staticTestClient, values map[string]cty.Value) (*terraform.InstanceState, diag.Diagnostics) {
		t.Helper()
		state := &terraform.InstanceState{}
		diff, err := staticTestDiff(r, state, values)
		if err != nil || diff == nil {
			t.Fatalf("diff %v, error %v", diff, err)
		}
		diff.RawConfig = staticTestConfig(r, values)
		return r.Apply(context.Background(), state, diff, c)
	}
	name := cty.StringVal("sip")
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		sip := []MikrotikItem{{".id": "*5", "name": "sip", "ports": "5060", "disabled": "false"}}

		c := &staticTestClient{transport: transport, items: sip}
		state, diags := create(c, map[string]cty.Value{"name": name, "ports": cty.SetVal([]cty.Value{cty.NumberIntVal(5060)})})
		if diags.HasError() || state.ID != "sip" || len(c.writes) != 1 {
			t.Fatalf("%v, state %v, writes %v", diags, state, c.writes)
		}
		if w := c.writes[0]; w.method != crudUpdate || w.item["ports"] != "5060" || w.item[KeyName] != "" ||
			!strings.Contains(w.path+w.item[".id"], "*5") {
			t.Errorf("sent %v, want an update of *5 without the name", w)
		}

		c = &staticTestClient{transport: transport, items: sip, fail: errors.New("refused")}
		if state, diags = create(c, map[string]cty.Value{"name": name, "sip_timeout": cty.StringVal("30m")}); !diags.HasError() || state != nil && state.ID != "" {
			t.Errorf("a refused create: %v, state %v", diags, state)
		}

		c = &staticTestClient{transport: transport}
		if state, diags = create(c, map[string]cty.Value{"name": name}); !diags.HasError() || len(c.writes) != 0 || state != nil && state.ID != "" {
			t.Errorf("a helper RouterOS does not have: %v, state %v, writes %v", diags, state, c.writes)
		}
	}
}

// The write works and the read after it does not: the state has what was
// written, not a secret and a comment cleared for the read.
func TestFailedReadAfterWrite(t *testing.T) {
	staticTestSetVersion(t)
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		c := &staticTestClient{transport: transport, items: []MikrotikItem{{".id": "*1", "area": "a"}},
			failRead: errors.New("timeout")}
		state, diags := staticTestApply(t, ResourceRoutingOspfInterface(),
			map[string]string{"area": "a", "auth_key": "old", "comment": "c"},
			map[string]cty.Value{"area": cty.StringVal("a"), "auth_key": cty.StringVal("new"), "comment": cty.StringVal("c")}, c)
		if !diags.HasError() || len(c.writes) != 1 {
			t.Fatalf("%v, writes %d", diags, len(c.writes))
		}
		for k, want := range map[string]string{"auth_key": "new", "comment": "c"} {
			if got := state.Attributes[k]; got != want {
				t.Errorf("%s = %q in the state, want %q", k, got, want)
			}
		}
	}
}

// After a reboot a dynamic item may have the RouterOS ID of a removed one: the
// read finds the item gone, and nothing is sent to delete it.
func TestDynamicItemIsAnother(t *testing.T) {
	staticTestSetVersion(t)
	ctx := context.Background()
	for name, r := range map[string]*schema.Resource{
		"arp": ResourceIpArp(), "ospf interface": ResourceRoutingOspfInterface(), "romon port": ResourceToolRomonPort(),
		"bridge host": ResourceInterfaceBridgeHost(), "msti": ResourceInterfaceBridgeMsti(),
		"mst override": ResourceInterfaceBridgePortMstOverride(), "l2tp-ether": ResourceInterfaceL2tpEther(),
	} {
		for _, dynamic := range []string{"true", "false"} {
			c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{{".id": "*1", "dynamic": dynamic}}}
			d := r.Data(&terraform.InstanceState{ID: "*1"})
			if diags := r.ReadContext(ctx, d, c); diags.HasError() {
				t.Fatalf("%s: %v", name, diags)
			}
			if gone := d.Id() == ""; gone != (dynamic == "true") {
				t.Errorf("%s: read of an item with dynamic=%s: gone %v", name, dynamic, gone)
			}
			d = r.Data(&terraform.InstanceState{ID: "*1"})
			diags := r.DeleteContext(ctx, d, c)
			if diags.HasError() || (len(diags) == 1) != (dynamic == "true") {
				t.Errorf("%s: delete of an item with dynamic=%s: %v, want a warning for a dynamic one", name, dynamic, diags)
			}
			if sent := len(c.writes) > 0; sent != (dynamic == "false") || d.Id() != "" {
				t.Errorf("%s: delete of an item with dynamic=%s: sent %v, ID %q", name, dynamic, c.writes, d.Id())
			}
		}

		// One that somebody removed on the router: nothing to delete, and a warning.
		gone := &staticTestClient{transport: TransportREST}
		d := r.Data(&terraform.InstanceState{ID: "*1"})
		diags := r.DeleteContext(ctx, d, gone)
		if diags.HasError() || len(diags) != 1 || len(gone.writes) != 0 || d.Id() != "" {
			t.Errorf("%s: delete of an item that is gone: %v, sent %v, ID %q, want a warning", name, diags, gone.writes, d.Id())
		}

		// An item that cannot be read is still there: it stays in the state.
		c := &staticTestClient{transport: TransportREST, failRead: errors.New("no route"), writes: make([]staticTestWrite, 1)}
		d = r.Data(&terraform.InstanceState{ID: "*1"})
		if diags := r.DeleteContext(ctx, d, c); !diags.HasError() || d.Id() != "*1" {
			t.Errorf("%s: delete with a failed read: %v, ID %q", name, diags, d.Id())
		}
	}
}

// An attribute removed from the configuration changes nothing on the router.
func TestInterfacesRemovedAttribute(t *testing.T) {
	staticTestSetVersion(t)
	tunnel := map[string]cty.Value{"name": cty.StringVal("t"), "remote_address": cty.StringVal("2001:db8::1")}
	ether := map[string]cty.Value{"name": cty.StringVal("t")}
	port := map[string]cty.Value{"interface": cty.StringVal("ether3"), "identifier": cty.NumberIntVal(1)}
	for _, tc := range []struct {
		resource         *schema.Resource
		config           map[string]cty.Value
		attribute, value string
	}{
		{ResourceInterfaceIpipv6(), tunnel, "local_address", "2001:db8::2"},
		{ResourceInterfaceL2tpEther(), ether, "local_address", "192.0.2.1"},
		{ResourceInterfaceL2tpEther(), ether, "connect_to", "192.0.2.1"},
		{ResourceInterfaceL2tpEther(), ether, "connect_to", "peer.example.net"},
		{ResourceInterfaceBridgePortMstOverride(), port, "priority", "0x20"},
	} {
		state := map[string]string{"id": "*1", tc.attribute: tc.value}
		for k, v := range tc.config {
			if v.Type() == cty.String {
				state[k] = v.AsString()
			} else {
				state[k] = "1"
			}
		}
		diff, err := staticTestDiff(tc.resource, &terraform.InstanceState{ID: "*1", Attributes: state}, tc.config)
		if err != nil {
			t.Fatal(err)
		}
		if diff != nil && !diff.Empty() {
			t.Errorf("%s = %s removed: %v, want no change", tc.attribute, tc.value, diff)
		}
	}
}

// What RouterOS writes in another way is no change.
func TestInterfacesSameValue(t *testing.T) {
	staticTestSetVersion(t)
	tunnel := func(attribute, value string) map[string]cty.Value {
		config := map[string]cty.Value{"name": cty.StringVal("t"), "remote_address": cty.StringVal("2001:db8::1")}
		config[attribute] = cty.StringVal(value)
		return config
	}
	l2tp := func(attribute, value string) map[string]cty.Value {
		return map[string]cty.Value{"name": cty.StringVal("t"), attribute: cty.StringVal(value)}
	}
	msti := func(ranges ...string) map[string]cty.Value {
		var set []cty.Value
		for _, r := range ranges {
			set = append(set, cty.StringVal(r))
		}
		return map[string]cty.Value{"bridge": cty.StringVal("b"), "identifier": cty.NumberIntVal(1),
			"vlan_mapping": cty.SetVal(set)}
	}
	mst := func(priority string) map[string]cty.Value {
		return map[string]cty.Value{"interface": cty.StringVal("ether3"), "identifier": cty.NumberIntVal(1),
			"priority": cty.StringVal(priority)}
	}
	ipipv6, ether := ResourceInterfaceIpipv6(), ResourceInterfaceL2tpEther()
	for _, tc := range []struct {
		resource *schema.Resource
		reply    MikrotikItem
		config   map[string]cty.Value
		same     bool
	}{
		{ipipv6, MikrotikItem{"remote-address": "2001:db8::1"}, tunnel("remote_address", "2001:DB8:0::1@main"), true},
		{ipipv6, MikrotikItem{"remote-address": "2001:db8::1"}, tunnel("remote_address", "2001:db8::2"), false},
		{ipipv6, MikrotikItem{"remote-address": ""}, tunnel("remote_address", "::%ether1"), true},
		{ipipv6, MikrotikItem{"remote-address": "@vrf1"}, tunnel("remote_address", "::@vrf1"), true},
		{ipipv6, MikrotikItem{"remote-address": "@vrf1"}, tunnel("remote_address", "::"), false},
		{ipipv6, MikrotikItem{"local-address": "2001:db8::2"}, tunnel("local_address", "2001:DB8:0::2"), true},
		{ipipv6, MikrotikItem{"local-address": "2001:db8::2"}, tunnel("local_address", "2001:db8::3"), false},
		{ipipv6, MikrotikItem{"keepalive": "10s,5"}, tunnel("keepalive", "10"), true},
		{ipipv6, MikrotikItem{"keepalive": "10s,5"}, tunnel("keepalive", "10s,10"), false},
		{ether, MikrotikItem{"connect-to": "2001:db8::2"}, l2tp("connect_to", "2001:DB8:0::2@main"), true},
		{ether, MikrotikItem{"connect-to": "0.0.0.0"}, l2tp("connect_to", "::"), true},
		{ether, MikrotikItem{"connect-to": "192.0.2.1"}, l2tp("connect_to", "192.0.2.2"), false},
		{ether, MikrotikItem{"local-address": "2001:db8::2"}, l2tp("local_address", "2001:DB8:0::2"), true},
		{ether, MikrotikItem{"local-address": "192.0.2.1"}, l2tp("local_address", "::ffff:192.0.2.1"), true},
		{ResourceInterfaceBridgeMsti(), MikrotikItem{"vlan-mapping": "10-12,14"}, msti("14", "10", "11-12"), true},
		{ResourceInterfaceBridgeMsti(), MikrotikItem{"vlan-mapping": "10-12,14"}, msti("10-14"), false},
		{ResourceInterfaceBridgePortMstOverride(), MikrotikItem{"priority": "0xf0"}, mst("240"), true},
		{ResourceInterfaceBridgePortMstOverride(), MikrotikItem{"priority": "0xf0"}, mst("0xF0"), true},
		{ResourceInterfaceBridgePortMstOverride(), MikrotikItem{"priority": "0xf0"}, mst("0xe0"), false},
	} {
		item := MikrotikItem{".id": "*1"}
		for k, v := range map[string]string{"name": "t", "remote-address": "2001:db8::1", "bridge": "b",
			"identifier": "1", "interface": "ether3"} {
			if _, ok := tc.resource.Schema[KebabToSnake(k)]; ok {
				item[k] = v
			}
		}
		for k, v := range tc.reply {
			item[k] = v
		}
		d := tc.resource.Data(&terraform.InstanceState{ID: "*1"})
		c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{item}}
		if diags := tc.resource.ReadContext(context.Background(), d, c); len(diags) != 0 {
			t.Fatal(diags)
		}
		diff, err := staticTestDiff(tc.resource, d.State(), tc.config)
		if err != nil {
			t.Fatal(err)
		}
		if same := diff == nil || diff.Empty(); same != tc.same {
			t.Errorf("%v on the router, %v: no change %v, want %v (%v)", tc.reply, tc.config, same, tc.same, diff)
		}
	}
}

// RouterOS lists the priorities of a port in an MST instance as 0x00 to 0xf0
// and takes nothing else.
func TestMstPortPriority(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceInterfaceBridgePortMstOverride()
	for value, want := range map[string]string{"0": "0x00", "32": "0x20", "240": "0xf0", "0xF0": "0xf0", "0x20": "0x20"} {
		if _, errs := r.Schema["priority"].ValidateFunc(value, "priority"); len(errs) > 0 {
			t.Errorf("%s: %v", value, errs)
		}
		config := map[string]cty.Value{"interface": cty.StringVal("ether3"), "identifier": cty.NumberIntVal(1),
			"priority": cty.StringVal(value)}
		c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{{".id": "*1", "priority": want}}}
		_, diags := staticTestApply(t, r, map[string]string{"interface": "ether3", "identifier": "1", "priority": "0x80"},
			config, c)
		if diags.HasError() || len(c.writes) != 1 || c.writes[0].item["priority"] != want {
			t.Errorf("%s: update sent %v, %v, want %s", value, c.writes, diags, want)
		}
		c.writes = nil
		diff, err := staticTestDiff(r, &terraform.InstanceState{}, config)
		if err != nil {
			t.Fatal(err)
		}
		diff.RawConfig = staticTestConfig(r, config)
		_, diags = r.Apply(context.Background(), nil, diff, c)
		if len(c.writes) != 1 || c.writes[0].item["priority"] != want {
			t.Errorf("%s: create sent %v, %v, want %s", value, c.writes, diags, want)
		}
	}
	for _, value := range []string{"", "33", "256", "040", "0XF0", "0b100000", "0x2_0", "+32"} {
		if _, errs := r.Schema["priority"].ValidateFunc(value, "priority"); len(errs) == 0 {
			t.Errorf("%q: no error", value)
		}
	}
}

func TestTunnelAddressValidation(t *testing.T) {
	ipipv6, ether := ResourceInterfaceIpipv6().Schema, ResourceInterfaceL2tpEther().Schema
	for _, tc := range []struct {
		schema *schema.Schema
		value  string
		valid  bool
	}{
		{ipipv6["local_address"], "2001:db8::1", true}, {ipipv6["local_address"], "::", true},
		{ipipv6["local_address"], "192.0.2.1", false}, {ipipv6["local_address"], "fe80::1%ether1", false},
		{ipipv6["local_address"], "2001:db8::1@main", false}, {ipipv6["local_address"], "", false},
		{ipipv6["remote_address"], "", false}, {ipipv6["remote_address"], "fe80::1%ether1@vrf1", true},
		{ether["connect_to"], "peer.example.net@vrf1", true}, {ether["connect_to"], "0.0.0.0", true},
		{ether["connect_to"], "2001:db8::1", true}, {ether["connect_to"], "", false},
		{ether["connect_to"], "fe80::1%ether1", false}, {ether["connect_to"], "192.0.2.1,192.0.2.2", false},
	} {
		if _, errs := tc.schema.ValidateFunc(tc.value, "attribute"); (len(errs) == 0) != tc.valid {
			t.Errorf("%q: %v, want valid %v", tc.value, errs, tc.valid)
		}
	}
}

// RouterOS keeps the address of an L2TPv3 interface when it gets a name, and
// the name when it gets 0.0.0.0, also after an address that hid it.
func TestL2tpEtherConnectToReplaces(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceInterfaceL2tpEther()
	const unknown = "(known after apply)"
	for _, tc := range []struct {
		from, to string
		replace  bool
	}{
		{"", "192.0.2.1", false}, {"0.0.0.0@vrf1", "peer.example.net", false},
		{"192.0.2.1", unknown, false}, {"peer.example.net", unknown, false},
		{"192.0.2.1", "peer.example.net", true}, {"2001:db8::1", "peer.example.net@vrf1", true},
		{"peer.example.net", "0.0.0.0", true}, {"peer.example.net", "::", true},
		{"0.0.0.0", "peer.example.net", false}, {"peer.example.net", "other.example.net", false},
		{"peer.example.net", "192.0.2.1", true}, {"", "peer.example.net", false}, {"192.0.2.1", "2001:db8::1", false}, {"192.0.2.1", "0.0.0.0", false},
	} {
		to := cty.StringVal(tc.to)
		if tc.to == unknown {
			to = cty.UnknownVal(cty.String)
		}
		diff, err := staticTestDiff(r, &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
			"name": "t", "connect_to": tc.from}},
			map[string]cty.Value{"name": cty.StringVal("t"), "connect_to": to})
		if err != nil || diff == nil {
			t.Fatalf("%v: %v, %v", tc, diff, err)
		}
		if diff.RequiresNew() != tc.replace {
			t.Errorf("%s to %s: replaced %v, want %v", tc.from, tc.to, diff.RequiresNew(), tc.replace)
		}
	}
}

// The entry for all interfaces is taken over and left behind, and RouterOS
// gets no argument it refuses there.
func TestRomonPortAll(t *testing.T) {
	staticTestSetVersion(t)
	ctx := context.Background()
	r := ResourceToolRomonPort()
	all := MikrotikItem{".id": "*1", "interface": "all", "cost": "100", "forbid": "false", "disabled": "false"}

	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		c := &staticTestClient{transport: transport, items: []MikrotikItem{all}}
		config := map[string]cty.Value{"interface": cty.StringVal("all"), "forbid": cty.True, "disabled": cty.False}

		diff, err := staticTestDiff(r, &terraform.InstanceState{}, config)
		if err != nil {
			t.Fatal(err)
		}
		diff.RawConfig = staticTestConfig(r, config)
		state, diags := r.Apply(ctx, &terraform.InstanceState{}, diff, c)
		if diags.HasError() || state.ID != "*1" {
			t.Fatalf("create: %v, ID %v", diags, state)
		}
		if len(c.writes) != 1 || c.writes[0].method != crudUpdate {
			t.Fatalf("create: want one update, got %v", c.writes)
		}

		d := r.Data(&terraform.InstanceState{ID: "*1", RawConfig: staticTestConfig(r, config),
			Attributes: map[string]string{"interface": "all", "forbid": "true"}})
		if diags := r.UpdateContext(ctx, d, c); diags.HasError() {
			t.Fatal(diags)
		}
		if len(c.writes) != 2 {
			t.Fatalf("update: want one more write, got %v", c.writes)
		}
		for _, w := range c.writes {
			_, iface := w.item["interface"]
			_, disabled := w.item["disabled"]
			if iface || disabled || w.item["forbid"] != "yes" && w.item["forbid"] != "true" {
				t.Errorf("sent %v, want forbid and neither interface nor disabled", w.item)
			}
		}

		diags = r.DeleteContext(ctx, d, c)
		if diags.HasError() || len(diags) != 1 || diags[0].Severity != diag.Warning {
			t.Errorf("delete: want one warning, got %v", diags)
		}
		if len(c.writes) != 2 || d.Id() != "" {
			t.Errorf("delete: writes %v, ID %q", c.writes[2:], d.Id())
		}
	}

	if _, err := staticTestDiff(r, &terraform.InstanceState{},
		map[string]cty.Value{"interface": cty.StringVal("all"), "disabled": cty.True}); err == nil {
		t.Error("disabled entry for all interfaces: no error")
	}

	// The disabled of the port before is not in the configuration.
	if _, err := staticTestDiff(r, &terraform.InstanceState{ID: "*2", Attributes: map[string]string{"id": "*2",
		"interface": "ether2", "disabled": "true"}},
		map[string]cty.Value{"interface": cty.StringVal("all")}); err != nil {
		t.Errorf("disabled port to all: %v", err)
	}

	// From one interface to all and back is another entry; between two interfaces it is not.
	for _, tc := range []struct {
		from, to string
		replace  bool
	}{{"all", "ether2", true}, {"ether2", "all", true}, {"ether2", "ether3", false}} {
		diff, err := staticTestDiff(r, &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
			"interface": tc.from}}, map[string]cty.Value{"interface": cty.StringVal(tc.to)})
		if err != nil || diff == nil {
			t.Fatalf("%v: %v %v", tc, diff, err)
		}
		if diff.RequiresNew() != tc.replace {
			t.Errorf("%s to %s: replaced %v, want %v", tc.from, tc.to, diff.RequiresNew(), tc.replace)
		}
	}
}

// Another type is a new provider, without the secret of the old one.
func TestKeymatProviderType(t *testing.T) {
	r := ResourceSystemKeymatProvider()
	state := &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "name": "k", "type": "hkdf",
		"hkdf_secret": strings.Repeat("00", 32), "hkdf_hash": "sha256"}}
	config := map[string]cty.Value{"name": cty.StringVal("k"), "type": cty.StringVal("qkd"),
		"qkd_address": cty.StringVal("192.0.2.1")}
	diff, err := staticTestDiff(r, state, config)
	if err != nil {
		t.Fatal(err)
	}
	if !diff.RequiresNew() {
		t.Error("the type changes in place")
	}
	// Terraform then plans the new one without the old state.
	if diff, err = staticTestDiff(r, &terraform.InstanceState{}, config); err != nil {
		t.Fatal(err)
	}
	diff.RawConfig = staticTestConfig(r, config)
	c := &staticTestClient{transport: TransportREST}
	_, _ = r.Apply(context.Background(), &terraform.InstanceState{}, diff, c)
	for _, w := range c.writes {
		for k := range w.item {
			if strings.HasPrefix(k, "hkdf") {
				t.Errorf("sent %s to a qkd provider", k)
			}
		}
	}
	if len(c.writes) == 0 {
		t.Error("nothing was sent")
	}
}

func TestKeymatProviderKeySize(t *testing.T) {
	validate := ResourceSystemKeymatProvider().Schema["key_size"].ValidateFunc
	for size, valid := range map[int]bool{-8: false, 0: false, 8: true, 12: false, 128: true, 256: true} {
		if _, errs := validate(size, "key_size"); (len(errs) == 0) != valid {
			t.Errorf("%d: errors %v, want valid %v", size, errs, valid)
		}
	}
}

func TestBuiltinTrustStoreKeywordAlone(t *testing.T) {
	r := ResourceSystemCertificateSettings()
	for _, tc := range []struct {
		values []string
		valid  bool
	}{
		{[]string{"default"}, true}, {[]string{"untrusted"}, true}, {[]string{"dns", "fetch"}, true},
		{[]string{"default", "dns"}, false}, {[]string{"all", "fetch"}, false}, {[]string{"default", "untrusted"}, false},
	} {
		var values []cty.Value
		for _, v := range tc.values {
			values = append(values, cty.StringVal(v))
		}
		_, err := staticTestDiff(r, &terraform.InstanceState{},
			map[string]cty.Value{"builtin_trust_store": cty.SetVal(values)})
		if (err == nil) != tc.valid {
			t.Errorf("%v: error %v, want valid %v", tc.values, err, tc.valid)
		}
	}
}
