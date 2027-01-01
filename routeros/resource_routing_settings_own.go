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

// withFilterChains writes the settings only where each chain can accept a route. RouterOS takes the name of a chain that is
// not there, and then refuses every route: with connected-in-chain the router did not answer any more (7.25.3). Terraform
// can write the settings before the rules of the chain that they do not refer to.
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
			if why := filterChainFault(chain, *rules, ""); why != "" {
				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Error,
					Summary:       fmt.Sprintf("%s: the chain %q would refuse every route: %s", attribute, chain, why),
					Detail:        filterChainLost + " Nothing was changed. Refer here to the rule that accepts the rest, the last one of the chain, so that Terraform writes all rules first. " + filterChainWay,
					AttributePath: cty.GetAttrPath(attribute),
				})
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
