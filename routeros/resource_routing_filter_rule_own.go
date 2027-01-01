package routeros

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A chain that /routing/settings uses refuses every route that none of its rules accepts, and without a route the router
// can no longer be reached. Terraform changes the rules before the settings that refer to them, so a new name of a chain
// would leave the old one, which is still in use, without rules for a moment.

// writesFilterRule is for one change of a rule at a time: two rules that go together would each see the other one.
var writesFilterRule sync.Mutex

// reAccepts is for a rule that can accept a route, itself or by the chain that it jumps to. One with only return, or set,
// accepts nothing (7.24.8, 7.25.3 and 7.26rc4).
var reAccepts = regexp.MustCompile(`\b(accept|jump)\b`)

// filterRuleAccepts tells whether a rule can accept a route. RouterOS shows a rule that is off as inactive, too, and one
// that it cannot use, such as a jump to a chain that is not there.
func filterRuleAccepts(rule MikrotikItem) bool {
	return !BoolFromMikrotikJSON(rule["disabled"]) && !BoolFromMikrotikJSON(rule["inactive"]) && reAccepts.MatchString(rule["rule"])
}

// usesOfFilterChain returns the settings that name a chain.
func usesOfFilterChain(chain string, c Client) ([]string, error) {
	settings, err := ReadItems(nil, "/routing/settings", c)
	if err != nil {
		if strings.Contains(err.Error(), "no such command") {
			return nil, nil // A release without the menu.
		}
		return nil, fmt.Errorf("cannot tell whether /routing/settings uses the chain %q: %w", chain, err)
	}
	var uses []string
	for _, attribute := range slices.Sorted(maps.Keys(routingFilterChains)) {
		if chain != "" && len(*settings) > 0 && (*settings)[0][routingFilterChains[attribute]] == chain {
			uses = append(uses, attribute)
		}
	}
	return uses, nil
}

// lastAccepting tells whether the rule is the only one of its chain that can accept a route.
func lastAccepting(id, chain string, c Client) (bool, error) {
	rules, err := ReadItems(nil, "/routing/filter/rule", c)
	if err != nil {
		return false, fmt.Errorf("cannot tell whether the chain %q has other rules: %w", chain, err)
	}
	last := false
	for _, rule := range *rules {
		if rule["chain"] != chain || !filterRuleAccepts(rule) {
			continue
		}
		if rule[".id"] != id {
			return false, nil
		}
		last = true
	}
	return last, nil
}

// filterRuleChange is what the plan of a rule and its update have in common.
type filterRuleChange interface {
	Id() string
	GetChange(key string) (any, any)
}

// checkFilterRule refuses a new chain for a rule that is on while the old chain is in use, and to turn the last rule off
// that accepts a route there.
func checkFilterRule(d filterRuleChange, c Client) error {
	before, after := d.GetChange("chain")
	wasOff, off := d.GetChange(KeyDisabled)
	chain := before.(string)
	moved := after.(string) != "" && after.(string) != chain // It is empty while nobody knows it: the apply asks again.
	if d.Id() == "" || wasOff.(bool) || !moved && !off.(bool) {
		return nil
	}
	uses, err := usesOfFilterChain(chain, c)
	if err != nil || len(uses) == 0 {
		return err
	}
	const lost = "A chain refuses every route that none of its rules accepts, and the router could no longer be reached. This rule was not changed."
	used := chainInUse(uses, chain)
	if moved {
		return fmt.Errorf("%s, so this rule cannot go to the chain %q. %s Add the rules of the new chain next to the old ones, name the new "+
			"chain in routeros_routing_settings, and apply that. Then remove the old rules in a second apply", used, after, lost)
	}
	if last, err := lastAccepting(d.Id(), chain, c); err != nil || !last {
		return err
	}
	return fmt.Errorf("%s, and this is the last rule there that accepts a route, so it cannot be turned off. %s Name another chain in "+
		"routeros_routing_settings first, or none, and apply that", used, lost)
}

func filterRuleDiff(_ context.Context, d *schema.ResourceDiff, m interface{}) error {
	c, ok := m.(Client)
	if !ok {
		return nil
	}
	return checkFilterRule(d, c)
}

// updateFilterRule asks again: another rule can have changed since the plan.
func updateFilterRule(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		writesFilterRule.Lock()
		defer writesFilterRule.Unlock()
		if err := checkFilterRule(d, m.(Client)); err != nil {
			d.Partial(true) // Nothing was sent.
			return diag.FromErr(err)
		}
		return ResourceUpdate(ctx, s, d, m)
	}
}

// filterChainWait is how long the removal of a rule waits for the settings to leave its chain.
var filterChainWait = 10 * time.Second

// deleteFilterRule keeps the last rule that accepts a route in a chain that is in use. A plan cannot tell that: a destroy
// of everything takes the chain out of the settings, too. Terraform does both at the same time when the settings do not
// refer to the rule, so the rule waits a while.
func deleteFilterRule(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		c, chain := m.(Client), d.Get("chain").(string)
		try := func() (uses []string, diags diag.Diagnostics) {
			writesFilterRule.Lock()
			defer writesFilterRule.Unlock()
			uses, err := usesOfFilterChain(chain, c)
			if err != nil {
				return nil, diag.FromErr(err)
			}
			if len(uses) > 0 {
				if last, err := lastAccepting(d.Id(), chain, c); err != nil || last {
					return uses, diag.FromErr(err)
				}
			}
			return nil, ResourceDelete(ctx, s, d, m)
		}
		for end := time.Now().Add(filterChainWait); ; {
			uses, diags := try()
			if len(uses) == 0 || diags.HasError() {
				return diags
			}
			if time.Now().After(end) {
				return diag.Errorf("%s, and this is the last rule there that accepts a route, so it cannot be removed or replaced. A chain "+
					"refuses every route that none of its rules accepts, and the router could no longer be reached. The rule is still there. "+
					"Name another chain in routeros_routing_settings first, or none, and apply that", chainInUse(uses, chain))
			}
			select {
			case <-ctx.Done():
				return diag.FromErr(ctx.Err())
			case <-time.After(filterChainWait / 10):
			}
		}
	}
}

func chainInUse(uses []string, chain string) string {
	verb := "uses"
	if len(uses) > 1 {
		verb = "use"
	}
	return fmt.Sprintf("%s in /routing/settings %s the chain %q", strings.Join(uses, " and "), verb, chain)
}
