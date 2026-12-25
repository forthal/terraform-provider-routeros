package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// upgradedBools has every attribute that was the string "yes" or "no" in a
// release and is a bool now. TestStringsToBoolsTable fails when one is missing.
var upgradedBools = map[string][]string{
	"/interface/ethernet/switch/egress-vlan-translation":  {"pcp_propagation"},
	"/interface/ethernet/switch/ingress-vlan-translation": {"pcp_propagation", "sa_learning"},
	"/ip/cloud":                        {"update_time"},
	"/ip/firewall/connection/tracking": {"loose_tcp_tracking"},
	"/ip/traffic-flow/ipfix": {
		"bytes", "dst_address", "dst_address_mask", "dst_mac_address", "dst_port", "first_forwarded", "gateway",
		"icmp_code", "icmp_type", "igmp_type", "in_interface", "ip_header_length", "ip_total_length",
		"ipv6_flow_label", "is_multicast", "last_forwarded", "nat_dst_address", "nat_dst_port", "nat_events",
		"nat_src_address", "nat_src_port", "out_interface", "packets", "protocol", "src_address",
		"src_address_mask", "src_mac_address", "src_port", "sys_init_time", "tcp_ack_num", "tcp_flags",
		"tcp_seq_num", "tcp_window_size", "tos", "ttl", "udp_length",
	},
}

// Every string of release 2.6.0 that is a bool now is in the table and has an
// upgrader for the state of that release, and every row of the table is one.
func TestStringsToBoolsTable(t *testing.T) {
	seen := map[string]bool{}
	resources := Provider().ResourcesMap
	for name, released := range releasedStrings(t) {
		r := resources[name]
		if r == nil {
			continue
		}
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		for _, key := range released.attrs {
			if a := attributeOf(r.Schema, key); a == nil || a.Type != schema.TypeBool {
				continue
			}
			seen[path+" "+key] = true
			if !slices.Contains(upgradedBools[path], key) {
				t.Errorf("%s (%s): %s was a string in release 2.6.0 and is not in upgradedBools", name, path, key)
			}
			if !slices.ContainsFunc(r.StateUpgraders, func(u schema.StateUpgrader) bool {
				return u.Version == released.version && slices.Contains(stringAttributes(u.Type), key)
			}) {
				t.Errorf("%s: %s was a string in release 2.6.0 (schema version %d) and has no state upgrader: "+
					"add it to upgradeStringsToBools", name, key, released.version)
			}
		}
	}
	for path, attrs := range upgradedBools {
		for _, key := range attrs {
			if !seen[path+" "+key] {
				t.Errorf("%s %s: no resource has it as a string in release 2.6.0 and as a bool now", path, key)
			}
		}
	}
}

// The state of every older schema version, with each of the attributes as RouterOS or a configuration wrote it,
// goes through the provider server as in Terraform. The upgraded state then plans no change for a configuration
// with the same bool, and none for one that leaves the attribute out.
func TestStringsToBoolsUpgrade(t *testing.T) {
	ctx := context.Background()
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	null := cty.NullVal(cty.Bool)
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		ty := r.CoreConfigSchema().ImpliedType()
		for _, key := range upgradedBools[path] {
			for _, u := range r.StateUpgraders {
				if !slices.Contains(stringAttributes(u.Type), key) {
					t.Errorf("%s: %s is no string in the state type of version %d", name, key, u.Version)
				}
				for _, c := range []struct {
					name  string
					state map[string]any
					want  cty.Value
				}{
					{"yes", map[string]any{key: "yes"}, cty.True},
					{"true", map[string]any{key: "true"}, cty.True},
					{"no", map[string]any{key: "no"}, cty.False},
					{"false", map[string]any{key: "false"}, cty.False},
					{"empty", map[string]any{key: ""}, null},
					{"null", map[string]any{key: nil}, null},
					{"left out", map[string]any{}, null},
				} {
					t.Run(fmt.Sprintf("%s/%s/v%d/%s", name, key, u.Version, c.name), func(t *testing.T) {
						c.state["id"] = "*1"
						js, err := json.Marshal(c.state)
						if err != nil {
							t.Fatal(err)
						}
						resp, err := server.UpgradeResourceState(ctx, &tfprotov5.UpgradeResourceStateRequest{
							TypeName: name, Version: int64(u.Version), RawState: &tfprotov5.RawState{JSON: js},
						})
						if err != nil || len(resp.Diagnostics) != 0 {
							t.Fatal(err, resp.Diagnostics)
						}
						state, err := msgpack.Unmarshal(resp.UpgradedState.MsgPack, ty)
						if err != nil {
							t.Fatalf("the upgraded state does not fit the current schema: %v", err)
						}
						if got := state.GetAttr(key); !got.RawEquals(c.want) {
							t.Fatalf("state %s: got %#v, want %#v", js, got, c.want)
						}
						for _, config := range []cty.Value{c.want, null} {
							if planned := planAttribute(t, server, name, ty, state, key, config); !planned.RawEquals(c.want) {
								t.Errorf("state %s, configuration %#v: planned %#v, want no change", js, config, planned)
							}
						}
					})
				}
			}
		}
	}
}

// planAttribute is the planned value of the attribute key for a configuration with only this value.
func planAttribute(t *testing.T, server tfprotov5.ProviderServer, name string, ty cty.Type, state cty.Value, key string,
	value cty.Value) cty.Value {
	t.Helper()
	encode := func(v cty.Value) *tfprotov5.DynamicValue {
		b, err := msgpack.Marshal(v, ty)
		if err != nil {
			t.Fatal(err)
		}
		return &tfprotov5.DynamicValue{MsgPack: b}
	}
	proposed := state.AsValueMap()
	proposed[key] = value
	config := map[string]cty.Value{}
	for k, v := range proposed {
		config[k] = cty.NullVal(v.Type())
	}
	config[key] = value
	resp, err := server.PlanResourceChange(context.Background(), &tfprotov5.PlanResourceChangeRequest{
		TypeName: name, PriorState: encode(state), ProposedNewState: encode(cty.ObjectVal(proposed)),
		Config: encode(cty.ObjectVal(config)),
	})
	if err != nil || len(resp.Diagnostics) != 0 {
		t.Fatal(err, resp.Diagnostics)
	}
	planned, err := msgpack.Unmarshal(resp.PlannedState.MsgPack, ty)
	if err != nil {
		t.Fatal(err)
	}
	return planned.GetAttr(key)
}

// The upgraders a resource already has run first, and their state type has the
// new bools as the strings they were.
func TestStringsToBoolsAfterOlderUpgraders(t *testing.T) {
	r := &schema.Resource{SchemaVersion: 1, Schema: map[string]*schema.Schema{
		"flag":  {Type: schema.TypeBool, Optional: true},
		"other": {Type: schema.TypeBool, Optional: true},
	}}
	r.StateUpgraders = []schema.StateUpgrader{{Version: 0, Type: r.CoreConfigSchema().ImpliedType()}}
	upgradeStringsToBools(r, "flag")
	if r.SchemaVersion != 2 || len(r.StateUpgraders) != 2 || r.StateUpgraders[1].Version != 1 {
		t.Fatalf("schema version %d, upgraders %+v", r.SchemaVersion, r.StateUpgraders)
	}
	for _, u := range r.StateUpgraders {
		if u.Type.AttributeType("flag") != cty.String || u.Type.AttributeType("other") != cty.Bool {
			t.Errorf("version %d: %#v", u.Version, u.Type)
		}
	}
}

// Why the fragment matcher of the firewall is not a bool: without the layer of
// provider_left_out_attributes.go, the SDK plans no change when a bool set to
// false is removed from the configuration, and the rule would keep matching
// fragment=no. The string plans the removal.
func TestFragmentRemovalIsPlanned(t *testing.T) {
	plan := func(r *schema.Resource, key string, old cty.Value) cty.Value {
		p := &schema.Provider{ResourcesMap: map[string]*schema.Resource{"test": r}}
		ty := r.CoreConfigSchema().ImpliedType()
		state := nullAttributes(ty)
		state["id"], state[key] = cty.StringVal("*1"), old
		return planAttribute(t, schema.NewGRPCProviderServer(p), "test", ty, cty.ObjectVal(state), key, cty.NullVal(old.Type()))
	}
	for _, name := range []string{"filter", "mangle", "nat", "raw"} {
		r := Provider().ResourcesMap["routeros_ip_firewall_"+name]
		for _, old := range []string{"false", "true"} {
			if got := plan(r, "fragment", cty.StringVal(old)); !got.IsNull() {
				t.Errorf("%s: fragment = %s removed: planned %#v, want null", name, old, got)
			}
		}
	}
	sdkBool := &schema.Resource{Read: schema.Noop, Create: schema.Noop, Update: schema.Noop, Delete: schema.Noop,
		Schema: map[string]*schema.Schema{"flag": {Type: schema.TypeBool, Optional: true}}}
	if got := plan(sdkBool, "flag", cty.False); got.IsNull() {
		t.Error("the SDK plans the removal of a false bool now: provider_left_out_attributes.go does not have to")
	}
}

// Every way to write fragment is the same as what RouterOS reads back, and the other value is a change.
func TestFragmentSpellings(t *testing.T) {
	server := schema.NewGRPCProviderServer(Provider())
	same := map[string]string{"true": "true", "yes": "true", "false": "false", "no": "false"}
	for _, table := range []string{"filter", "mangle", "nat", "raw"} {
		name := "routeros_ip_firewall_" + table
		ty := Provider().ResourcesMap[name].CoreConfigSchema().ImpliedType()
		for config, want := range same {
			for _, router := range []string{"true", "false"} {
				state := nullAttributes(ty)
				state["id"], state["fragment"] = cty.StringVal("*1"), cty.StringVal(router)
				got := planAttribute(t, server, name, ty, cty.ObjectVal(state), "fragment", cty.StringVal(config))
				if unchanged := got.RawEquals(cty.StringVal(router)); unchanged != (want == router) {
					t.Errorf("%s: router %s, configuration %q: planned %#v", name, router, config, got)
				}
			}
		}
	}
}

// fragment on the router: a rule without it never gets one, every way to write it shows no change after it is
// applied, and removing it is planned and unsets it.
func TestAccFirewallFragment(t *testing.T) {
	for _, r := range []struct{ table, chain, action string }{
		{"filter", "forward", "accept"}, {"mangle", "prerouting", "passthrough"},
		{"nat", "dstnat", "accept"}, {"raw", "prerouting", "accept"},
	} {
		name, path := "routeros_ip_firewall_"+r.table, "/ip/firewall/"+r.table
		config := func(comment, fragment string) string {
			if fragment != "" {
				fragment = "fragment = " + fragment
			}
			return fmt.Sprintf("%s\nresource %q \"test\" {\n  chain = %q\n  action = %q\n  disabled = true\n  comment = %q\n  %s\n}\n",
				providerConfig, name, r.chain, r.action, "t048-fragment "+comment, fragment)
		}
		onRouter := func(want string) resource.TestCheckFunc {
			return func(s *terraform.State) error {
				var item MikrotikItem
				if err := testCheckResourceExists(name+".test", path, &item)(s); err != nil {
					return err
				}
				if got, ok := item["fragment"]; got != want || ok != (want != "") {
					return fmt.Errorf("fragment on the router: %q (set: %v), want %q", got, ok, want)
				}
				return nil
			}
		}
		update := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(name+".test", plancheck.ResourceActionUpdate),
		}}
		for _, transport := range testNames {
			t.Run(r.table+"/"+transport, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, transport)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, name),
					Steps: []resource.TestStep{
						{Config: config("a", ""), Check: onRouter("")},
						{Config: config("b", ""), Check: onRouter("")},
						{Config: config("b", "false"), ConfigPlanChecks: update, Check: onRouter("false")},
						{Config: config("b", `"false"`), PlanOnly: true},
						{Config: config("b", `"no"`), PlanOnly: true},
						{Config: config("b", ""), ConfigPlanChecks: update, Check: onRouter("")},
						{Config: config("c", ""), Check: onRouter("")},
						{Config: config("c", `"no"`), ConfigPlanChecks: update, Check: onRouter("false")},
						{Config: config("c", `"yes"`), ConfigPlanChecks: update, Check: onRouter("true")},
						{Config: config("c", "true"), PlanOnly: true},
						{Config: config("c", `"true"`), PlanOnly: true},
						{Config: config("c", "false"), ConfigPlanChecks: update, Check: onRouter("false")},
						{Config: config("c", "true"), ConfigPlanChecks: update, Check: onRouter("true")},
						{Config: config("c", ""), ConfigPlanChecks: update, Check: onRouter("")},
					},
				})
			})
		}
	}
}

// The bools of the CRS VLAN translations, which no test router has: left out, nothing is sent for a new item and an
// item keeps its value when another attribute changes; true to false and back is sent.
func TestCrsVlanTranslationBools(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	for _, name := range []string{"ingress", "egress"} {
		t.Run(name, func(t *testing.T) {
			p := Provider()
			resourceName := "routeros_interface_ethernet_switch_crs_" + name + "_vlan_translation"
			path, _ := p.ResourcesMap[resourceName].Schema[MetaResourcePath].Default.(string)
			fields := upgradedBools[path]
			if len(fields) == 0 {
				t.Fatalf("no bools for %s", path)
			}
			c := &ruleTestClient{items: map[string]MikrotikItem{}}
			config := func(comment, value string) string {
				var b strings.Builder
				for _, f := range fields {
					if value != "" {
						fmt.Fprintf(&b, "  %s = %s\n", f, value)
					}
				}
				return fmt.Sprintf("resource %q \"test\" {\n  ports = [\"ether1\"]\n  comment = %q\n%s}\n",
					resourceName, comment, b.String())
			}
			onRouter := func(want string) resource.TestCheckFunc {
				return func(*terraform.State) error {
					for _, item := range c.items {
						for _, f := range fields {
							got, ok := item[SnakeToKebab(f)]
							if ok != (want != "") || (ok && BoolFromMikrotikJSON(got) != (want == "true")) {
								return fmt.Errorf("%s on the router: %q (set: %v), want %q", f, got, ok, want)
							}
						}
					}
					return nil
				}
			}
			// What a router has for an item that was added without them.
			routerValue := func(value string) func() {
				return func() {
					c.mu.Lock()
					defer c.mu.Unlock()
					for _, item := range c.items {
						for _, f := range fields {
							item[SnakeToKebab(f)] = value
						}
					}
				}
			}
			testRuleUnitTest(t, p, c,
				resource.TestStep{Config: config("a", ""), Check: onRouter("")},
				resource.TestStep{PreConfig: routerValue("true"), Config: config("a", ""), PlanOnly: true},
				resource.TestStep{Config: config("b", ""), Check: onRouter("true")},
				resource.TestStep{Config: config("b", "false"), Check: onRouter("false")},
				resource.TestStep{Config: config("b", ""), PlanOnly: true},
				resource.TestStep{Config: config("c", ""), Check: onRouter("false")},
				resource.TestStep{Config: config("c", "true"), Check: onRouter("true")},
				resource.TestStep{Config: config("c", "false"), Check: onRouter("false")},
			)
		})
	}
}
