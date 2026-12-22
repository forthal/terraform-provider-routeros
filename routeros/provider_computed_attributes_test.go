package routeros

import (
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
