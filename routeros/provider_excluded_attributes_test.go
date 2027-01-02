package routeros

import (
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// excludedAttributes are the attributes of the generated resources of which RouterOS takes one: it refuses a second one, or
// drops one of the two without a word. The list is by hand, so that a schema that loses the check fails.
var excludedAttributes = map[string]string{
	"routeros_interface_vpls":                      "cisco_static_id vpls_id",
	"routeros_ip_media":                            "allowed_hostname allowed_ip",
	"routeros_routing_bgp_vpls":                    "cisco_id site_id",
	"routeros_routing_filter_community_ext_list":   "communities regexp",
	"routeros_routing_filter_community_large_list": "communities regexp",
	"routeros_routing_filter_community_list":       "communities regexp",
	"routeros_routing_filter_select_rule":          "do_group_num do_group_prfx do_jump do_select_num do_select_prfx do_take do_where",
	"routeros_routing_pimsm_bsr_candidate":         "scope4 scope6",
	"routeros_routing_rip_interface_template":      "key_chain password",
}

// excludes tells whether the validation of a resource with these attributes says that they exclude each other.
func excludes(t *testing.T, name string, r *schema.Resource, attributes map[string]cty.Value) bool {
	t.Helper()
	ty := r.CoreConfigSchema().ImpliedType()
	config := nullAttributes(ty)
	for name, v := range attributes {
		config[name] = v
	}
	b, err := msgpack.Marshal(cty.ObjectVal(config), ty)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := schema.NewGRPCProviderServer(&schema.Provider{ResourcesMap: map[string]*schema.Resource{name: r}}).ValidateResourceTypeConfig(t.Context(),
		&tfprotov5.ValidateResourceTypeConfigRequest{TypeName: name, Config: &tfprotov5.DynamicValue{MsgPack: b}})
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(resp.Diagnostics, func(d *tfprotov5.Diagnostic) bool {
		text := d.Summary + d.Detail
		return d.Severity == tfprotov5.DiagnosticSeverityError &&
			(strings.Contains(text, "conflicts with") || strings.Contains(text, "only one of") && strings.Contains(text, "can be specified"))
	})
}

func TestExcludedAttributes(t *testing.T) {
	resources := Provider().ResourcesMap
	value := func(ty cty.Type) cty.Value {
		switch {
		case ty == cty.Number:
			return cty.NumberIntVal(1)
		case ty.IsListType():
			return cty.ListVal([]cty.Value{cty.StringVal("1")})
		case ty.IsSetType():
			return cty.SetVal([]cty.Value{cty.StringVal("1")})
		}
		return cty.StringVal("1")
	}
	for name, list := range excludedAttributes {
		r, attributes := resources[name], strings.Fields(list)
		types := r.CoreConfigSchema().ImpliedType()
		for i, a := range attributes {
			one := value(types.AttributeType(a))
			if excludes(t, name, r, map[string]cty.Value{a: one}) {
				t.Errorf("%s: %s alone is refused", name, a)
			}
			for _, b := range attributes[i+1:] {
				other := value(types.AttributeType(b))
				if !excludes(t, name, r, map[string]cty.Value{a: one, b: other}) {
					t.Errorf("%s: %s and %s are not refused", name, a, b)
				}
				// It can still turn out to be null, so the apply decides: TestExcludedAttributeUnknown.
				if excludes(t, name, r, map[string]cty.Value{a: one, b: cty.UnknownVal(other.Type())}) {
					t.Errorf("%s: %s is refused with a %s that is not known yet", name, a, b)
				}
			}
		}
	}
	for name := range generatedResources {
		for a, s := range resources[name].Schema {
			for _, b := range slices.Concat(s.ConflictsWith, s.ExactlyOneOf) {
				if known := strings.Fields(excludedAttributes[name]); !slices.Contains(known, a) || !slices.Contains(known, b) {
					t.Errorf("%s: %s and %s exclude each other: add them to excludedAttributes", name, a, b)
				}
			}
		}
	}
}

// What the plan does not know yet the apply checks before it writes anything.
func TestExcludedAttributeUnknown(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path = "/routing/filter/community-list"
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleRoutingFilterCommunityList})
	tf := newTerraformCLI(t)
	config := func(output string) string {
		return `
resource "terraform_data" "it" {
  input = "^65001:"
}

resource "routeros_routing_filter_community_list" "test" {
  list        = "lifecycle"
  communities = ["65001:1"]
  regexp      = ` + output + `
}
`
	}
	const both, it, test = "terraform_data.it.output", "create terraform_data.it", "routeros_routing_filter_community_list.test"
	tf.plan(config(both)).does(it, "create "+test)
	for _, each := range tf.applyFails(config(both)).split(2) { // One for each of the two attributes, with the text of the plugin SDK, which is part of the provider.
		each.refuses(test, "only one of `communities,regexp` can be specified")
	}
	f.mu.Lock()
	if len(f.menus[path]) != 0 {
		t.Errorf("the router has %v", f.menus[path])
	}
	f.mu.Unlock()
	newTerraformCLI(t).apply(config(both+` == "" ? "a" : null`)).does(it, "create "+test)
}
