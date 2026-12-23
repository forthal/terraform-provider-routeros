package routeros

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// computedAttributes were required, or removed when left out, and RouterOS has
// a value of its own for them. Left out, they keep the value of the router.
var computedAttributes = map[string]cty.Value{
	"routeros_interface_wireguard listen_port":  cty.NumberIntVal(35561),
	"routeros_routing_table name":               cty.StringVal("rtab-1"),
	"routeros_system_logging action":            cty.StringVal("memory"),
	"routeros_tool_graphing_queue simple_queue": cty.StringVal("all"),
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
