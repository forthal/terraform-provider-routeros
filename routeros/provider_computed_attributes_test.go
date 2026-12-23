package routeros

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// computedAttributes were required, or removed when left out, and RouterOS has
// a value of its own for them. Left out, they keep the value of the router.
var computedAttributes = map[string]cty.Value{
	"routeros_interface_wireguard listen_port":  cty.NumberIntVal(35561),
	"routeros_routing_table name":               cty.StringVal("rtab-1"),
	"routeros_system_logging action":            cty.StringVal("memory"),
	"routeros_tool_graphing_queue simple_queue": cty.StringVal("all"),
	"routeros_zerotier port":                    cty.NumberIntVal(9994),
	"routeros_zerotier_controller network":      cty.StringVal("1234567812345678"),
}

func TestComputedAttributes(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	for of, router := range computedAttributes {
		name, key, _ := strings.Cut(of, " ")
		r := Provider().ResourcesMap[name]
		if r == nil || r.Schema[key] == nil || r.Schema[key].Required {
			t.Errorf("%s: no attribute that may be left out", of)
			continue
		}
		ty := r.CoreConfigSchema().ImpliedType()
		state := nullAttributes(ty)
		state["id"], state[key] = cty.StringVal("*1"), router
		if got := planAttribute(t, server, name, ty, cty.ObjectVal(state), key, cty.NullVal(router.Type())); !got.RawEquals(router) {
			t.Errorf("%s left out: planned %#v, want %#v", of, got, router)
		}
		// Creating: unknown until RouterOS picks the value.
		if got := planAttribute(t, server, name, ty, cty.ObjectVal(nullAttributes(ty)), key, cty.NullVal(router.Type())); got.IsKnown() && !got.IsNull() {
			t.Errorf("%s left out of a new item: planned %#v", of, got)
		}
	}
}

// An empty text, such as that of a variable, counts as left out.
func TestEmptyIsLeftOut(t *testing.T) {
	for _, c := range []struct {
		resource, attr string
		config         map[string]string
	}{
		{"routeros_system_logging", "action", map[string]string{"prefix": "x"}},
		{"routeros_tool_graphing_queue", "simple_queue", map[string]string{"comment": "x"}},
		{"routeros_zerotier_controller", "network", map[string]string{"name": "c", "instance": "zt1"}},
	} {
		router := MikrotikItem{".id": "*1", SnakeToKebab(c.attr): "of the router"}
		for k, v := range c.config {
			router[k] = v
		}
		for _, value := range []string{"", "x1"} {
			config := maps.Clone(c.config)
			config[c.attr] = value
			sent, after := testApplySent(t, c.resource, nil, config, &queueTypeTestClient{item: router})
			if v := after[c.attr]; v.IsNull() || v.AsString() != "of the router" {
				t.Errorf("%s with %s = %q: %#v in the state", c.resource, c.attr, value, v)
			}
			if got, ok := sent[SnakeToKebab(c.attr)]; got != value || ok != (value != "") {
				t.Errorf("%s with %s = %q: sent %v", c.resource, c.attr, value, sent)
			}
		}
	}
	for v, want := range map[cty.Value]bool{cty.NullVal(cty.String): true, cty.StringVal(""): true, cty.StringVal("a"): false,
		cty.UnknownVal(cty.String): false, cty.False: false, cty.Zero: false} {
		if got := isLeftOut(v); got != want {
			t.Errorf("isLeftOut(%#v) = %v", v, got)
		}
	}
}

// The network of a ZeroTier controller belongs to the instance: left out, that
// of the old instance is not sent with a new one.
func TestZerotierControllerNetwork(t *testing.T) {
	prior := map[string]string{"id": "*1", "name": "c", "instance": "zt1", "network": "1111"}
	router := MikrotikItem{".id": "*1", "name": "c", "instance": "zt2", "network": "2222"}
	for _, c := range []struct {
		config map[string]string
		sent   string // the network
		after  string
	}{
		{map[string]string{"name": "c", "instance": "zt2"}, "", "2222"},
		{map[string]string{"name": "c", "instance": "zt2", "network": ""}, "", "2222"},
		{map[string]string{"name": "c", "instance": "zt2", "network": "3333"}, "3333", "2222"},
	} {
		sent, after := testApplySent(t, "routeros_zerotier_controller", prior, c.config, &queueTypeTestClient{item: router})
		if sent["instance"] != "zt2" || sent["network"] != c.sent {
			t.Errorf("%v: sent %v", c.config, sent)
		}
		if got := after["network"].AsString(); got != c.after {
			t.Errorf("%v: network = %q in the state, want %q", c.config, got, c.after)
		}
	}
	// Refused, the state keeps what the router has.
	_, after := testApplySent(t, "routeros_zerotier_controller", prior, map[string]string{"name": "c", "instance": "zt2"},
		&queueTypeTestClient{item: router, refuse: errors.New("refused")})
	for k, want := range map[string]string{"instance": "zt1", "network": "1111"} {
		if v := after[k]; v.IsNull() || v.AsString() != want {
			t.Errorf("%s = %#v in the state after a refused update, want %q", k, v, want)
		}
	}
}

// An update of a controller that has every optional attribute in the
// configuration has nothing to leave out.
func TestZerotierControllerAllConfigured(t *testing.T) {
	const name = "routeros_zerotier_controller"
	config := map[string]string{
		"broadcast": "true", "comment": "new", "disabled": "false", "instance": "zt1", "ip_range": "192.0.2.10-192.0.2.20",
		"ip6_6plane": "false", "ip6_range": "2001:db8::1-2001:db8::9", "ip6_rfc4193": "false", "mtu": "1400", "multicast_limit": "32",
		"name": "c", "network": "1111", "private": "true", "routes": "192.0.2.0/24",
	}
	for attr, s := range ResourceZerotierController().Schema {
		if _, ok := config[attr]; !ok && s.Optional && !reMetadataFields.MatchString(attr) {
			t.Errorf("%s is not in the configuration", attr)
		}
	}
	prior := maps.Clone(config)
	prior["id"], prior["comment"] = "*1", "old"
	router := MikrotikItem{".id": "*1"}
	for attr, v := range config {
		router[SnakeToKebab(attr)] = v
	}
	sent, after := testApplySent(t, name, prior, config, &queueTypeTestClient{item: router})
	for _, attr := range []string{"comment", "ip_range", "ip6_range", "mtu", "network", "routes"} {
		if got := sent[SnakeToKebab(attr)]; got != config[attr] {
			t.Errorf("sent %s = %q, want %q", attr, got, config[attr])
		}
	}
	if got := after["comment"]; !got.RawEquals(cty.StringVal("new")) {
		t.Errorf("comment = %#v in the state", got)
	}
}

// The network of an address follows the address, as that of a new one does.
// RouterOS keeps the network of a /32, whether it is sent or not.
func TestIPAddressNetwork(t *testing.T) {
	for _, c := range []struct{ address, network, newAddress, newNetwork, sent string }{
		{"192.0.2.1/32", "192.0.2.1", "192.0.2.2", "", "192.0.2.2"},
		{"192.0.2.1/24", "192.0.2.0", "192.0.2.1/32", "", "192.0.2.1"},
		{"192.0.2.1/24", "192.0.2.0", "198.51.100.1/24", "", "198.51.100.0"},
		{"192.0.2.1/32", "192.0.2.1", "192.0.2.1/24", "", "192.0.2.0"},
		// RouterOS keeps the other end of a point-to-point link, which is not sent.
		{"192.0.2.1/32", "203.0.113.1", "192.0.2.2/32", "", ""},
		// It gives a /24 the network of the address, whatever is sent.
		{"192.0.2.1/32", "203.0.113.1", "192.0.2.1/24", "", ""},
		{"192.0.2.1/32", "192.0.2.1", "192.0.2.2/32", "203.0.113.1", "203.0.113.1"},
	} {
		config := map[string]string{"interface": "ether4", "address": c.newAddress, "comment": "x"}
		if c.newNetwork != "" {
			config["network"] = c.newNetwork
		}
		prior := map[string]string{"id": "*1", "interface": "ether4", "address": c.address, "network": c.network}
		// Another resource that uses the network must not get the old one.
		ty := ResourceIPAddress().CoreConfigSchema().ImpliedType()
		planned, err := msgpack.Unmarshal(testPlan(t, "routeros_ip_address", prior, config, &queueTypeTestClient{}).PlannedState.MsgPack, ty)
		if err != nil {
			t.Fatal(err)
		}
		if known := planned.GetAttr("network").IsKnown(); known != (c.newNetwork != "") {
			t.Errorf("%s to %s: planned network known: %v", c.address, c.newAddress, known)
		}
		sent, after := testApplySent(t, "routeros_ip_address", prior, config,
			&queueTypeTestClient{item: MikrotikItem{".id": "*1", "interface": "ether4", "address": c.newAddress, "network": "read"}})
		if got, ok := sent["network"]; got != c.sent || ok != (c.sent != "") {
			t.Errorf("%s with network %s to %s: sent network %q (%v), want %q", c.address, c.network, c.newAddress, got, ok, c.sent)
		}
		if got := after["network"].AsString(); got != "read" {
			t.Errorf("%s to %s: network = %q in the state", c.address, c.newAddress, got)
		}
	}
}

// Without a prefix length, an address that is no /32 on the router is refused
// before anything is sent: as a /32 it could cut the user off.
func TestIPAddressMissingPrefix(t *testing.T) {
	const name = "routeros_ip_address"
	config := func(address string) map[string]string {
		return map[string]string{"interface": "ether4", "address": address}
	}
	prior := func(address string) map[string]string {
		if address == "" {
			return nil // a new item
		}
		return map[string]string{"id": "*1", "interface": "ether4", "address": address, "network": "192.0.2.0"}
	}
	client := func() *queueTypeTestClient {
		return &queueTypeTestClient{item: MikrotikItem{".id": "*1", "interface": "ether4", "address": "192.0.2.1/24"}}
	}
	message := func(length string) string {
		return `address "192.0.2.1" has no prefix length and the router has /` + length +
			`: write "192.0.2.1/` + length + `" to keep it, or "192.0.2.1/32"`
	}
	for _, c := range []struct{ router, address, want string }{
		{"192.0.2.1/24", "192.0.2.1", message("24")},
		{"192.0.2.1/31", "192.0.2.1", message("31")},
		{"192.0.2.1/16", "192.0.2.1", message("16")},
		{"192.0.2.9/24", "192.0.2.1", message("24")}, // another address
		{"192.0.2.1/24", "192.0.2.1/24", ""},
		{"192.0.2.1/24", "192.0.2.1/32", ""},
		{"192.0.2.1/32", "192.0.2.1", ""},
		{"192.0.2.9/32", "192.0.2.1", ""},
		{"192.0.2.1/24", testUnknown, ""},
		{"", "192.0.2.1", ""},
	} {
		got := ""
		for _, d := range testPlanValues(t, name, prior(c.router), config(c.address), client()).Diagnostics {
			got += d.Summary
		}
		if got != c.want {
			t.Errorf("%q in the plan, %q on the router: %q, want %q", c.address, c.router, got, c.want)
		}
		if c.address == testUnknown || c.router == "" {
			continue
		}
		// Known only in the apply.
		plan := testPlan(t, name, prior(c.router), config(testUnknown), client())
		sent, after, diags := testApplyPlan(t, name, prior(c.router), config(c.address), plan, client())
		got = ""
		for _, d := range diags {
			got += d.Summary
		}
		if got != c.want || (sent == nil) != (c.want != "") {
			t.Errorf("%q in the apply, %q on the router: %q, want %q; sent %v", c.address, c.router, got, c.want, sent)
		}
		if v := after["address"]; c.want != "" && !v.RawEquals(cty.StringVal(c.router)) {
			t.Errorf("%q refused in the apply: %#v in the state, want %q", c.address, v, c.router)
		}
	}
}

// The same address in another form changes nothing.
func TestIPAddressNoChange(t *testing.T) {
	prior := map[string]string{"id": "*1", "interface": "ether4", "address": "192.0.2.1/32", "network": "192.0.2.1"}
	plan := testPlan(t, "routeros_ip_address", prior, map[string]string{"interface": "ether4", "address": "192.0.2.1"}, &queueTypeTestClient{})
	planned, err := msgpack.Unmarshal(plan.PlannedState.MsgPack, ResourceIPAddress().CoreConfigSchema().ImpliedType())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"address", "network"} {
		if got := planned.GetAttr(k); !got.RawEquals(cty.StringVal(prior[k])) {
			t.Errorf("planned %s: %#v", k, got)
		}
	}
}

// RouterOS refuses another interface or queue for a rule of these menus.
func TestGraphingReplaced(t *testing.T) {
	for of, attr := range map[string]string{"routeros_tool_graphing_interface": "interface", "routeros_tool_graphing_queue": "simple_queue"} {
		for value, want := range map[string]bool{"a": false, "b": true, "": false} {
			config := map[string]string{"comment": "changed"}
			if value != "" {
				config[attr] = value
			} else if attr == "interface" {
				continue // required
			}
			plan := testPlan(t, of, map[string]string{"id": "*1", attr: "a"}, config, &queueTypeTestClient{})
			if got := len(plan.RequiresReplace) > 0; got != want {
				t.Errorf("%s: %s from a to %q: replaced %v, want %v", of, attr, value, got, want)
			}
		}
	}
}
