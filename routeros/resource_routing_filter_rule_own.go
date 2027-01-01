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
// can no longer be reached. A rule that is on and that RouterOS cannot use, such as a jump to a chain without a rule that
// is on, spoils the whole chain, also next to a rule that accepts everything, and so it does in each chain that jumps
// there (7.24.8, 7.25.3 and 7.26rc4). Terraform changes a rule before what refers to it, so a new name of a chain would
// leave the old one, which is still in use, without rules for a moment.

// writesFilterRule is held alone by a change of a chain that is in use, and of the settings that name one: two rules that
// go together would each see the other one. The other changes share it, and run at the same time.
var writesFilterRule sync.RWMutex

var (
	reQuoted  = regexp.MustCompile(`"[^"]*"`)
	reAccept  = regexp.MustCompile(`(^|[\s;{}])accept($|[\s;{}])`)
	reJump    = regexp.MustCompile(`(?:^|[\s;{}])jump\s+([^\s;{}]+)`) // RouterOS takes no name in quotes there.
	ruleParts = []string{"chain", "rule", KeyDisabled}
)

func filterRuleOn(rule MikrotikItem) bool { return !BoolFromMikrotikJSON(rule["disabled"]) }

func filterRuleAccepts(rule MikrotikItem) bool {
	return reAccept.MatchString(reJump.ReplaceAllString(reQuoted.ReplaceAllString(rule["rule"], ""), " ")) // Not a chain named accept.
}

// filterRuleJumps returns the chains that a rule jumps to.
func filterRuleJumps(rule MikrotikItem) (chains []string) {
	for _, m := range reJump.FindAllStringSubmatch(reQuoted.ReplaceAllString(rule["rule"], ""), -1) {
		chains = append(chains, m[1])
	}
	return chains
}

// filterChains are the chains in use, by the name that the settings have, with those settings, and all rules.
type filterChains struct {
	settings map[string][]string
	rules    []MikrotikItem
}

// readFilterChains asks for the rules only when the settings name a chain.
func readFilterChains(c Client) (*filterChains, error) {
	settings, err := ReadItems(nil, "/routing/settings", c)
	if err != nil {
		if strings.Contains(err.Error(), "no such command") {
			return &filterChains{}, nil // A release without the menu.
		}
		return nil, fmt.Errorf("cannot tell whether /routing/settings uses the chain: %w", err)
	}
	f := &filterChains{settings: map[string][]string{}}
	for _, attribute := range slices.Sorted(maps.Keys(routingFilterChains)) {
		for _, item := range *settings {
			if chain := item[routingFilterChains[attribute]]; chain != "" {
				f.settings[chain] = append(f.settings[chain], attribute)
			}
		}
	}
	if len(f.settings) == 0 {
		return f, nil
	}
	rules, err := ReadItems(nil, "/routing/filter/rule", c)
	if err != nil {
		return nil, fmt.Errorf("cannot tell which rules the chains in /routing/settings have: %w", err)
	}
	f.rules = *rules
	return f, nil
}

// reached returns a chain and those that its rules jump to, over any number of steps.
func reached(chain string, rules []MikrotikItem) []string {
	chains := []string{chain}
	for i := 0; i < len(chains); i++ {
		for _, rule := range rules {
			if rule["chain"] != chains[i] || !filterRuleOn(rule) {
				continue
			}
			for _, next := range filterRuleJumps(rule) {
				if !slices.Contains(chains, next) {
					chains = append(chains, next)
				}
			}
		}
	}
	return chains
}

// uses says what uses a chain, or nothing.
func (f *filterChains) uses(chain string) string {
	for _, first := range slices.Sorted(maps.Keys(f.settings)) {
		if slices.Contains(reached(first, f.rules), chain) {
			return f.named(first, chain)
		}
	}
	return ""
}

func (f *filterChains) named(first, chain string) string {
	verb := "uses"
	if len(f.settings[first]) > 1 {
		verb = "use"
	}
	text := fmt.Sprintf("%s in /routing/settings %s the chain %q", strings.Join(f.settings[first], " and "), verb, first)
	if chain != first {
		text += fmt.Sprintf(", and its rules jump to the chain %q", chain)
	}
	return text
}

// filterChainFault says why a chain refuses every route, or nothing. later is the .id of a rule that may jump to a chain
// that is not there yet.
func filterChainFault(chain string, rules []MikrotikItem, later string) string {
	accepts := false
	for _, name := range reached(chain, rules) {
		for _, rule := range rules {
			if rule["chain"] != name || !filterRuleOn(rule) {
				continue
			}
			for _, next := range filterRuleJumps(rule) {
				if slices.ContainsFunc(rules, func(r MikrotikItem) bool { return r["chain"] == next && filterRuleOn(r) }) {
					continue
				}
				if later == "" || rule[".id"] != later {
					return fmt.Sprintf("the rule %q of the chain %q jumps to the chain %q, which has no rule that is on", rule["rule"], name, next)
				}
				accepts = true
			}
			if BoolFromMikrotikJSON(rule["inactive"]) || strings.TrimSpace(rule["rule"]) == "" {
				return fmt.Sprintf("RouterOS cannot use the rule %q of the chain %q", rule["rule"], name)
			}
			accepts = accepts || filterRuleAccepts(rule)
		}
	}
	if !accepts {
		return "no rule that is on accepts a route there"
	}
	return ""
}

// breaks says which chain in use refuses every route with other rules, and why. One that does so already is no reason.
func (f *filterChains) breaks(rules []MikrotikItem, chain, later string) (uses, why string) {
	for _, first := range slices.Sorted(maps.Keys(f.settings)) {
		if filterChainFault(first, f.rules, "") != "" {
			continue
		}
		if why = filterChainFault(first, rules, later); why != "" {
			if !slices.Contains(reached(first, f.rules), chain) {
				chain = first
			}
			return f.named(first, chain), why
		}
	}
	return "", ""
}

const (
	filterChainLost = "A chain refuses every route that none of its rules accepts, and every route when RouterOS cannot use one of its rules, so the router could no longer be reached."
	filterChainWay  = "For another name of a chain add the new rules next to the old ones, let routeros_routing_settings, or the rule that jumps there, " +
		"refer to the last of the new rules, and apply that. Then remove the old rules in a second apply. For another text in the last rule that accepts " +
		"a route, as when a list gets a rule before it, first add a second rule at the end that accepts the rest, and apply that"
)

// filterRuleChange is what the plan of a rule and its apply have in common.
type filterRuleChange interface {
	Id() string
	GetChange(key string) (any, any)
}

func filterRuleChanges(d filterRuleChange) bool {
	return slices.ContainsFunc(ruleParts, func(key string) bool {
		before, after := d.GetChange(key)
		return before != after
	})
}

// check refuses a change after which a chain in use refuses every route. In a plan the rest of the apply is open: the chain
// of a jump can come before the rule, and a value can be known only later. The apply asks again.
func (f *filterChains) check(d filterRuleChange, plan bool) error {
	after := MikrotikItem{".id": d.Id()}
	var old MikrotikItem
	rules := slices.Clone(f.rules)
	i := slices.IndexFunc(rules, func(r MikrotikItem) bool { return d.Id() != "" && r[".id"] == d.Id() })
	if i >= 0 {
		old, after = rules[i], maps.Clone(rules[i])
		delete(after, "inactive") // It is about the old rule.
	}
	for _, key := range ruleParts {
		switch _, v := d.GetChange(key); v := v.(type) {
		case bool:
			after[key] = BoolToMikrotikJSON(v)
		case string:
			if v != "" || !plan { // A plan has nothing for what nobody knows yet.
				after[key] = v
			}
		}
	}
	later := ""
	if plan {
		later = d.Id()
	}
	if i < 0 {
		rules = append(rules, after)
	} else {
		rules[i] = after
	}
	if old != nil && filterRuleOn(old) && old["chain"] != after["chain"] {
		if err := f.checkMove(old, after["chain"]); err != nil {
			return err
		}
	}
	if uses, why := f.breaks(rules, after["chain"], later); why != "" {
		return fmt.Errorf("%s, and after this change %s. %s Nothing was changed. %s", uses, why, filterChainLost, filterChainWay)
	}
	return nil
}

// checkMove refuses another chain for a rule that is on, unless it accepts nothing and one stays that does. The others can
// go in the same apply, and no rule knows that of the others.
func (f *filterChains) checkMove(old MikrotikItem, to string) error {
	can := func(r MikrotikItem) bool { return filterRuleAccepts(r) || len(filterRuleJumps(r)) > 0 }
	stays := slices.ContainsFunc(f.rules, func(r MikrotikItem) bool {
		return r[".id"] != old[".id"] && r["chain"] == old["chain"] && filterRuleOn(r) && can(r)
	})
	if stays && !can(old) {
		return nil
	}
	for _, first := range slices.Sorted(maps.Keys(f.settings)) {
		if slices.Contains(reached(first, f.rules), old["chain"]) && filterChainFault(first, f.rules, "") == "" {
			return fmt.Errorf("%s, so this rule cannot go to the chain %q: the rest of its rules can go in the same apply. %s Nothing was changed. %s",
				f.named(first, old["chain"]), to, filterChainLost, filterChainWay)
		}
	}
	return nil
}

func filterRuleDiff(_ context.Context, d *schema.ResourceDiff, m interface{}) error {
	c, ok := m.(Client)
	if !ok || d.Id() == "" || !filterRuleChanges(d) {
		return nil // The chain of a jump in a new rule can come in the same apply, which asks for it.
	}
	f, err := readFilterChains(c)
	if err != nil {
		return err
	}
	return f.check(d, true)
}

// guardFilterRule makes a change. It makes it alone, and only after check, when one of the chains is in use.
func guardFilterRule(c Client, chains []string, check func(*filterChains) error, write func() diag.Diagnostics) diag.Diagnostics {
	inUse := func(f *filterChains) bool {
		return slices.ContainsFunc(chains, func(chain string) bool { return f.uses(chain) != "" })
	}
	shared := func() (diags diag.Diagnostics, done bool) {
		writesFilterRule.RLock()
		defer writesFilterRule.RUnlock()
		f, err := readFilterChains(c)
		if err != nil {
			return diag.FromErr(err), true
		}
		if inUse(f) {
			return nil, false
		}
		return write(), true
	}
	if diags, done := shared(); done {
		return diags
	}
	writesFilterRule.Lock()
	defer writesFilterRule.Unlock()
	f, err := readFilterChains(c) // Another rule can have changed since.
	if err == nil {
		err = check(f)
	}
	if err != nil {
		return diag.FromErr(err)
	}
	return write()
}

// createFilterRule asks only for a rule that RouterOS may not be able to use. Another one takes no route away by itself.
func createFilterRule(s map[string]*schema.Schema) schema.CreateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		write := func() diag.Diagnostics { return ResourceCreate(ctx, s, d, m) }
		rule := MikrotikItem{"rule": d.Get("rule").(string)}
		if d.Get(KeyDisabled).(bool) || strings.TrimSpace(rule["rule"]) != "" && len(filterRuleJumps(rule)) == 0 {
			return write()
		}
		return guardFilterRule(m.(Client), []string{d.Get("chain").(string)}, func(f *filterChains) error { return f.check(d, false) }, write)
	}
}

func updateFilterRule(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		write := func() diag.Diagnostics { return ResourceUpdate(ctx, s, d, m) }
		if !filterRuleChanges(d) {
			return write()
		}
		before, after := d.GetChange("chain")
		return guardFilterRule(m.(Client), []string{before.(string), after.(string)}, func(f *filterChains) error {
			err := f.check(d, false)
			d.Partial(err != nil) // Nothing was sent.
			return err
		}, write)
	}
}

// filterChainWait is how long the removal of a rule waits for the settings, or a jump, to leave its chain.
var filterChainWait = 10 * time.Second

// deleteFilterRule keeps a rule that a chain in use needs. A plan cannot tell that: a destroy of everything takes the chain
// out of the settings, too. Terraform does both at the same time when the settings do not refer to the rule, so the rule
// waits a while.
func deleteFilterRule(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		chain := d.Get("chain").(string)
		for end := time.Now().Add(filterChainWait); ; {
			needed := ""
			diags := guardFilterRule(m.(Client), []string{chain}, func(f *filterChains) error {
				rest := slices.DeleteFunc(slices.Clone(f.rules), func(r MikrotikItem) bool { return r[".id"] == d.Id() })
				if uses, why := f.breaks(rest, chain, ""); why != "" {
					needed = fmt.Sprintf("%s, and without this rule %s, so it cannot be removed or replaced. %s The rule is still there. "+
						"Name another chain first where this one is named, or none, and apply that. %s", uses, why, filterChainLost, filterChainWay)
					return fmt.Errorf("%s", needed)
				}
				return nil
			}, func() diag.Diagnostics { return ResourceDelete(ctx, s, d, m) })
			if needed == "" || time.Now().After(end) {
				return diags
			}
			select {
			case <-ctx.Done():
				return diag.FromErr(ctx.Err())
			case <-time.After(filterChainWait / 10):
			}
		}
	}
}
