package routeros

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// A chain without an enabled rule refuses every route, and the router is gone.
func TestWithFilterChains(t *testing.T) {
	for _, tt := range []struct {
		name  string
		rule  MikrotikItem
		chain string
		want  string
	}{
		{"an enabled rule", MikrotikItem{"chain": "a", "disabled": "false"}, "a", ""},
		{"no value of disabled", MikrotikItem{"chain": "a"}, "a", ""},
		{"a disabled rule", MikrotikItem{"chain": "a", "disabled": "true"}, "a", `the chain "a" has no enabled rule`},
		{"another chain", MikrotikItem{"chain": "b"}, "a", `the chain "a" has no enabled rule`},
		{"no rule", nil, "a", `the chain "a" has no enabled rule`},
		{"no chain", nil, "", ""},
	} {
		for attribute := range routingFilterChains {
			wrote := false
			write := withFilterChains(func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
				wrote = true
				return nil
			})
			d := schema.TestResourceDataRaw(t, ResourceRoutingSettings().Schema, map[string]interface{}{attribute: tt.chain})
			diags := write(context.Background(), d, &removalClient{transport: TransportAPI, item: tt.rule})
			if wrote != (tt.want == "") || diags.HasError() == wrote || !wrote && !strings.Contains(diags[0].Summary, tt.want) {
				t.Errorf("%s, %s: wrote %v, says %v", tt.name, attribute, wrote, diags)
			}
		}
	}
}

func TestAccRoutingSettingsRefused(t *testing.T) {
	config := func(lines string) string {
		return providerConfig + "\nresource \"routeros_routing_settings\" \"test\" {\n" + lines + "\n}\n"
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testWithUsed(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config(`  connected_in_chain = "lifecycle-missing"`), ExpectError: regexp.MustCompile(`has no enabled rule`)},
					{Config: config(`  policy_rules = ["main", "local", "mangle", "vrf-lookup", "vrf-unreach"]`), ExpectError: regexp.MustCompile(`write\s+it\s+last`)},
				},
			})
		})
	}
}
