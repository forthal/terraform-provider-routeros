package routeros

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// routingFilterChains are the settings that name a chain of /routing/filter/rule, which then decides about routes.
var routingFilterChains = map[string]string{"connected_in_chain": "connected-in-chain", "dynamic_in_chain": "dynamic-in-chain"}

// withFilterChains writes the settings only where each chain has an enabled rule. RouterOS takes the name of a chain that
// is not there, and then refuses every route: with connected-in-chain the router did not answer any more (7.25.3).
func withFilterChains(write func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		var diags diag.Diagnostics
		var rules *[]MikrotikItem
		if slices.ContainsFunc(slices.Collect(maps.Keys(routingFilterChains)), func(a string) bool { return d.HasChange(a) }) {
			writesFilterRule.Lock() // No rule goes between the question and the write.
			defer writesFilterRule.Unlock()
		}
		for attribute := range routingFilterChains {
			chain := d.Get(attribute).(string)
			if chain == "" || !d.HasChange(attribute) {
				continue
			}
			if rules == nil {
				var err error
				if rules, err = ReadItems(nil, "/routing/filter/rule", m.(Client)); err != nil {
					return diag.FromErr(fmt.Errorf("cannot tell whether the chain %q has rules: %w", chain, err))
				}
			}
			on, inactive, unusable := 0, false, ""
			for _, r := range *rules {
				if r["chain"] != chain || BoolFromMikrotikJSON(r["disabled"]) {
					continue
				}
				on++
				if BoolFromMikrotikJSON(r["inactive"]) {
					inactive, unusable = true, r["rule"]
				}
			}
			refuse := func(summary, detail string) {
				diags = append(diags, diag.Diagnostic{Severity: diag.Error, Summary: summary, Detail: detail, AttributePath: cty.GetAttrPath(attribute)})
			}
			switch {
			case on == 0:
				refuse(fmt.Sprintf("%s: the chain %q has no enabled rule", attribute, chain),
					"A chain without rules refuses every route, and the router can no longer be reached. Nothing was changed. Add the "+
						"rules in routeros_routing_filter_rule first, and refer to one of them here, so that Terraform keeps the order. Keep them "+
						"while the chain is named here: for another name add new rules next to the old ones, and remove those in a second apply.")
			case inactive:
				refuse(fmt.Sprintf("%s: RouterOS cannot use a rule of the chain %q", attribute, chain),
					fmt.Sprintf("The rule %q is on, and RouterOS shows it as inactive, such as a jump to a chain that is not there. The chain can then "+
						"refuse every route, also with a rule that accepts the rest, and the router can no longer be reached. Nothing was changed. "+
						"Correct that rule first, or turn it off.", unusable))
			}
		}
		if diags.HasError() {
			d.Partial(true) // Nothing was sent.
			return diags
		}
		return write(ctx, d, m)
	}
}

// leaveFilterChains takes the chains away in a destroy, which leaves the other settings: Terraform removes the rules next.
func leaveFilterChains(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		path := s[MetaResourcePath].Default.(string)
		if m.(Client).GetTransport() == TransportREST {
			path += "/set"
		}
		none := MikrotikItem{}
		for _, argument := range routingFilterChains {
			none[argument] = ""
		}
		if err := m.(Client).SendRequest(crudPost, &URL{Path: path}, none, nil); err != nil {
			return diag.FromErr(err)
		}
		return SystemResourceDelete(ctx, s, d, m)
	}
}

// policyRulesDiff refuses an order that RouterOS does not keep: main,mangle,... reads back as mangle,...,main (7.25.3).
func policyRulesDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	config := d.GetRawConfig()
	if config.IsNull() || !config.IsKnown() {
		return nil
	}
	rules := config.GetAttr("policy_rules")
	if rules.IsNull() || !rules.IsWhollyKnown() || rules.LengthInt() == 0 {
		return nil
	}
	list := rules.AsValueSlice()
	for i, rule := range list {
		if !rule.IsNull() && rule.AsString() == "main" && i != len(list)-1 {
			return errors.New(`policy_rules: RouterOS keeps "main" at the end, so write it last`)
		}
	}
	return nil
}
