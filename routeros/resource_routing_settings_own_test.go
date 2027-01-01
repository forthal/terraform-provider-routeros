package routeros

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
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
		{"a rule that RouterOS cannot use", MikrotikItem{"chain": "a", "rule": "jump b", "inactive": "true"}, "a", `cannot use a rule of the chain "a"`},
		{"one that is off and inactive", MikrotikItem{"chain": "a", "disabled": "true", "inactive": "true"}, "a", `the chain "a" has no enabled rule`},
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

// What the plan and the apply refuse while a chain is in use, and the way to another name in two applies. The chain only has
// the dynamic routes: the router answers in any case.
func TestAccRoutingFilterChainInUse(t *testing.T) {
	rule := func(name, chain, more string) string {
		return testFilterRule(name, `"`+chain+`"`, "accept", more)
	}
	settings := func(name string) string {
		return testRoutingSettings("  dynamic_in_chain = routeros_routing_filter_rule." + name + ".chain")
	}
	uses := func(chain string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			c, done, err := testRouterClient()
			if err != nil {
				return err
			}
			defer done()
			if f, err := readFilterChains(c); err != nil || !strings.Contains(f.uses(chain), "dynamic_in_chain") || filterChainFault(chain, f.rules, "") != "" {
				return fmt.Errorf("the chain %s is not in use, or refuses every route: %+v %v", chain, f, err)
			}
			return nil
		}
	}
	jumps := func(name, chain, to string) string { // The chain lifecycle-in only jumps to the other one.
		return rule(name, chain, "") + testFilterRule("in", `"lifecycle-in"`, "jump ${routeros_routing_filter_rule."+to+".chain}", "") + settings("in")
	}
	const broken = "lifecycle-broken"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testWithUsed(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/filter/rule", "routeros_routing_filter_rule"),
				Steps: []resource.TestStep{
					{Config: providerConfig + rule("a", "lifecycle-a", "") + settings("a"), Check: uses("lifecycle-a")},
					{Config: providerConfig + rule("a", "lifecycle-b", "") + settings("a"), ExpectError: regexp.MustCompile(`this\s+rule\s+cannot\s+go\s+to\s+the\s+chain`)},
					{Config: providerConfig + rule("a", "lifecycle-a", "  disabled = true\n") + settings("a"), ExpectError: regexp.MustCompile(`no\s+rule\s+that\s+is\s+on\s+accepts\s+a\s+route\s+there`)},
					{Config: providerConfig + rule("a", "lifecycle-a", "") + rule("b", "lifecycle-b", "") + settings("b"), Check: uses("lifecycle-b")},
					{Config: providerConfig + rule("b", "lifecycle-b", "") + settings("b"), Check: uses("lifecycle-b")},
					{
						Config: providerConfig + rule("b", "lifecycle-b", "") + testFilterRule("c", `"`+broken+`"`, "jump lifecycle-missing", "") +
							testFilterRule("d", "routeros_routing_filter_rule.c.chain", "accept", "") + settings("d"),
						ExpectError: regexp.MustCompile(`cannot\s+use\s+a\s+rule\s+of\s+the\s+chain`),
					},
					{Config: providerConfig + rule("b", "lifecycle-b", "") + settings("b"), Check: uses("lifecycle-b")},
					{Config: providerConfig + rule("b", "lifecycle-b", "") + jumps("s", "lifecycle-s", "s"), Check: uses("lifecycle-s")},
					{Config: providerConfig + jumps("s", "lifecycle-s", "s"), Check: uses("lifecycle-s")},
					{Config: providerConfig + jumps("s", "lifecycle-t", "s"), ExpectError: regexp.MustCompile(`its\s+rules\s+jump\s+to\s+the\s+chain`)},
					{
						Config:      providerConfig + jumps("s", "lifecycle-s", "s") + testFilterRule("c", `"lifecycle-s"`, "jump lifecycle-missing", ""),
						ExpectError: regexp.MustCompile(`which\s+has\s+no\s+rule\s+that\s+is\s+on`),
					},
					{Config: providerConfig + rule("s", "lifecycle-s", "") + jumps("t", "lifecycle-t", "t"), Check: uses("lifecycle-t")},
					{Config: providerConfig + jumps("t", "lifecycle-t", "t"), Check: uses("lifecycle-t")},
				},
			})
		})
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
