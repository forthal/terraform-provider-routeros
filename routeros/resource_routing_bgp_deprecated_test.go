package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The BGP connection and template attributes whose parameters no supported RouterOS release takes point to the
// attribute that replaced them, and that attribute exists.
func TestBGPDeprecatedAttributesNameReplacement(t *testing.T) {
	instance := ResourceRoutingBgpInstance().Schema
	for name, res := range map[string]*schema.Resource{
		"routeros_routing_bgp_connection": ResourceRoutingBgpConnection(),
		"routeros_routing_bgp_template":   ResourceRoutingBgpTemplate(),
	} {
		input := res.Schema["input"].Elem.(*schema.Resource).Schema
		for _, tt := range []struct {
			attr        *schema.Schema
			path        string
			replacement string
			exists      bool
		}{
			{res.Schema["cluster_id"], "cluster_id", "`cluster_id` of `routeros_routing_bgp_instance`", instance["cluster_id"] != nil},
			{res.Schema["router_id"], "router_id", "`router_id` of `routeros_routing_bgp_instance`", instance["router_id"] != nil},
			{input["ignore_as_path_len"], "input.ignore_as_path_len",
				"`ignore_as_path_len` of `routeros_routing_bgp_instance`", instance["ignore_as_path_len"] != nil},
			{input["accept_unknown"], "input.accept_unknown", "`input.filter_unknown`", input["filter_unknown"] != nil},
		} {
			if tt.attr == nil {
				t.Errorf("%s.%s: no such attribute", name, tt.path)
				continue
			}
			if !strings.Contains(tt.attr.Deprecated, tt.replacement) {
				t.Errorf("%s.%s: deprecation %q does not name %s", name, tt.path, tt.attr.Deprecated, tt.replacement)
			}
			if !tt.exists {
				t.Errorf("%s.%s: replacement %s does not exist", name, tt.path, tt.replacement)
			}
		}
	}
}
