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

// A chain where no enabled rule accepts a route refuses every route, and the router is gone.
func TestWithFilterChains(t *testing.T) {
	const noneAccepts = `the chain "a" would refuse every route: no rule that is on accepts a route there`
	for _, tt := range []struct {
		name  string
		rule  MikrotikItem
		chain string
		want  string
	}{
		{"a rule that accepts", MikrotikItem{"chain": "a", "rule": "accept", "disabled": "false"}, "a", ""},
		{"no value of disabled", MikrotikItem{"chain": "a", "rule": "accept"}, "a", ""},
		{"a disabled rule", MikrotikItem{"chain": "a", "rule": "accept", "disabled": "true"}, "a", noneAccepts},
		{"another chain", MikrotikItem{"chain": "b", "rule": "accept"}, "a", noneAccepts},
		{"only reject", MikrotikItem{"chain": "a", "rule": "reject"}, "a", noneAccepts},
		{"a rule that RouterOS cannot use", MikrotikItem{"chain": "a", "rule": "accept", "inactive": "true"}, "a", `cannot use the rule "accept" of the chain "a"`},
		{"one that is off and inactive", MikrotikItem{"chain": "a", "rule": "accept", "disabled": "true", "inactive": "true"}, "a", noneAccepts},
		{"no rule", nil, "a", noneAccepts},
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
						ExpectError: regexp.MustCompile(`would\s+refuse\s+every\s+route:\s+the\s+rule\s+"jump\s+lifecycle-missing"`),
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
					{Config: config(`  connected_in_chain = "lifecycle-missing"`), ExpectError: regexp.MustCompile(`would\s+refuse\s+every\s+route`)},
					{Config: config(`  policy_rules = ["main", "local", "mangle", "vrf-lookup", "vrf-unreach"]`), ExpectError: regexp.MustCompile(`write\s+it\s+last`)},
				},
			})
		})
	}
}
