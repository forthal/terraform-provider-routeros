package routeros

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// testChains has the settings and the rules of Terraform and of an artificial router.
type testChains struct {
	testTerraform
	f *fakeRouter
}

func newTestChains(t *testing.T) testChains {
	wait := filterChainWait
	filterChainWait = 200 * time.Millisecond
	t.Cleanup(func() { filterChainWait = wait })
	return testChains{testTerraform{t, t.TempDir()}, testFakeRouter(t, &lifecycleRun{path: "/routing/settings", settings: true})}
}

func (c testChains) want(config, command string, want ...string) {
	c.t.Helper()
	c.contains(c.run(NewProviderServer, config, command), want...)
}

// rules returns the rules of the router, as chain: rule.
func (c testChains) rules() (rules []string) {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	for _, r := range c.f.menus["/routing/filter/rule"] {
		off := ""
		if BoolFromMikrotikJSON(r["disabled"]) {
			off = "off "
		}
		rules = append(rules, off+r["chain"]+": "+r["rule"])
	}
	slices.Sort(rules)
	return rules
}

// setting changes the settings of the router as somebody else would, and returns them.
func (c testChains) setting(change MikrotikItem) MikrotikItem {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	c.f.menus["/routing/settings"][0].set(change)
	return maps.Clone(c.f.menus["/routing/settings"][0])
}

func testFilterRule(name, chain, rule, more string) string {
	return "resource \"routeros_routing_filter_rule\" \"" + name + "\" {\n  chain = " + chain + "\n  rule = \"" + rule + "\"\n" + more + "}\n"
}

const (
	testGuestRule = "if (dst in 192.0.2.0/24) { reject }"
	testRestChain = "routeros_routing_filter_rule.rest.chain"
)

func testRoutingSettings(lines string) string {
	return "resource \"routeros_routing_settings\" \"test\" {\n" + lines + "\n}\n"
}

// A chain that the settings use keeps its rules, as the settings change after the rules: the plan refuses a new name, and
// to turn the last rule off that accepts a route.
func TestFilterChainInUse(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	example := func(chain, guest, rest string) string {
		return testFilterRule("guest", `"`+chain+`"`, testGuestRule, guest) +
			testFilterRule("rest", "routeros_routing_filter_rule.guest.chain", "accept", rest) +
			testRoutingSettings("  dynamic_in_chain = "+testRestChain)
	}
	c := newTestChains(t)
	both := []string{"a: accept", "a: " + testGuestRule}
	stays := func(want ...string) {
		t.Helper()
		if got := c.rules(); !slices.Equal(got, want) || c.setting(nil)["dynamic-in-chain"] != "a" {
			t.Errorf("the router has the rules %q and the settings %v, want %q and the chain a", got, c.setting(nil), want)
		}
	}
	c.want(example("a", "", ""), "apply -auto-approve", "3 added")
	stays(both...)
	c.want(example("b", "", ""), "!plan", "dynamic_in_chain in /routing/settings uses the chain", "this rule cannot go to the chain", "second apply")
	c.want(example("a", "", "  disabled = true\n"), "!plan", "the last rule there that accepts a route", "cannot be turned off")
	c.want(example("a", "  disabled = true\n", ""), "plan", "1 to change")
	// The name is known only in the apply.
	later := "resource \"terraform_data\" \"later\" {\n  input = \"b\"\n}\n" + strings.Replace(example("b", "", ""), `"b"`, "terraform_data.later.output", 1)
	c.want(later, "plan", "1 to add, 3 to change")
	c.want(later, "!apply -auto-approve", "this rule cannot go to the chain")
	stays(both...)
	// A plan does not show the provider what Terraform alone wants to replace.
	c.want(example("a", "", ""), "!apply -auto-approve -replace=routeros_routing_filter_rule.rest", "cannot be removed or replaced", "The rule is still there")
	stays(both...)
	// The way that the error names.
	old := strings.NewReplacer(`"guest"`, `"old_guest"`, `"rest"`, `"old_rest"`, "_rule.guest.", "_rule.old_guest.").Replace(
		testFilterRule("guest", `"a"`, testGuestRule, "") + testFilterRule("rest", "routeros_routing_filter_rule.guest.chain", "accept", ""))
	c.want(example("a", "", ""), "state mv routeros_routing_filter_rule.guest routeros_routing_filter_rule.old_guest")
	c.want(example("a", "", ""), "state mv routeros_routing_filter_rule.rest routeros_routing_filter_rule.old_rest")
	c.want(old+example("b", "", ""), "apply -auto-approve", "2 added, 1 changed, 1 destroyed")
	c.want(example("b", "", ""), "apply -auto-approve", "0 added, 0 changed, 2 destroyed")
	if got := c.rules(); !slices.Equal(got, []string{"b: accept", "b: " + testGuestRule}) || c.setting(nil)["dynamic-in-chain"] != "b" {
		t.Errorf("the router has the rules %q and the settings %v, want those of the chain b", got, c.setting(nil))
	}
}

// Two rules that go together would each leave the chain to the other one.
func TestFilterChainLastOfTwo(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	two := func(more string) string {
		return testFilterRule("one", `"a"`, "if (dst in 192.0.2.0/24) { accept }", more) + testFilterRule("two", `"a"`, "accept", more)
	}
	for name, change := range map[string]string{"turned off": two("  disabled = true\n"), "removed": ""} {
		t.Run(name, func(t *testing.T) {
			c := newTestChains(t)
			c.want(two(""), "apply -auto-approve", "2 added")
			c.setting(MikrotikItem{"connected-in-chain": "a"})
			c.want(change, "plan", "!Error")
			c.want(change, "!apply -auto-approve", "connected_in_chain in /routing/settings uses", "the last rule there that accepts a route")
			if on := slices.DeleteFunc(c.rules(), func(r string) bool { return strings.HasPrefix(r, "off ") }); len(on) != 1 {
				t.Errorf("the router has the rules %q, want one that is on", c.rules())
			}
			c.setting(MikrotikItem{"connected-in-chain": ""})
			c.want(change, "apply -auto-approve")
		})
	}
}

// A destroy takes both chains out of the settings before the first rule goes, and leaves the rest.
func TestRoutingSettingsDestroy(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	config := testFilterRule("rest", `"a"`, "accept", "") +
		testRoutingSettings("  dynamic_in_chain = "+testRestChain+"\n  connected_in_chain = "+testRestChain+"\n  check_gateway_ping_count = 4")
	c.want(config, "apply -auto-approve", "2 added")
	var used []string // What a chain was named for when a rule went.
	removed := 0
	c.f.broken = func(method, path string, _ MikrotikItem) bool {
		if method == http.MethodDelete && strings.HasPrefix(path, "/routing/filter/rule/") {
			removed++
			for _, argument := range routingFilterChains {
				if c.f.menus["/routing/settings"][0][argument] != "" {
					used = append(used, argument)
				}
			}
		}
		return false
	}
	c.want(config, "destroy -auto-approve", "2 destroyed")
	if now := c.setting(nil); removed != 1 || len(used) > 0 || now["connected-in-chain"] != "" || now["dynamic-in-chain"] != "" || now["check-gateway-ping-count"] != "4" {
		t.Errorf("%d rules removed while %q named the chain; the settings are %v", removed, used, now)
	}
}

// A chain that somebody set by hand is no reason for Terraform to destroy the settings before the rule: the rule waits.
func TestRoutingSettingsDestroyByHand(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	filterChainWait = 20 * time.Second
	config := testFilterRule("rest", `"a"`, "accept", "") + testRoutingSettings("  check_gateway_ping_count = 4")
	c.want(config, "apply -auto-approve", "2 added")
	c.setting(MikrotikItem{"connected-in-chain": "a", "dynamic-in-chain": "a"})
	c.want(config, "destroy -auto-approve", "2 destroyed")
	if now := c.setting(nil); len(c.rules()) != 0 || now["connected-in-chain"] != "" || now["dynamic-in-chain"] != "" {
		t.Errorf("the router has the rules %q and the settings %v", c.rules(), now)
	}
}

// An update asks for the rules of a chain as a create does, and writes nothing when they are missing.
func TestRoutingSettingsUpdate(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	rule := testFilterRule("rest", `"a"`, "accept", "")
	settings := func(lines string) string { return rule + testRoutingSettings("  check_gateway_ping_count = "+lines) }
	c.want(settings("3"), "apply -auto-approve", "2 added")
	for _, attribute := range []string{"connected_in_chain", "dynamic_in_chain"} {
		c.want(settings("4\n  "+attribute+" = \"missing\""), "!apply -auto-approve", attribute+": the chain \"missing\" has no enabled rule")
		if now := c.setting(nil); now[SnakeToKebab(attribute)] != "" || now["check-gateway-ping-count"] != "3" {
			t.Errorf("%s: the settings are %v", attribute, now)
		}
		c.want(settings("3"), "plan", "No changes")
	}
	c.want(settings("3\n  dynamic_in_chain = "+testRestChain), "apply -auto-approve", "1 changed")
	if now := c.setting(nil); now["dynamic-in-chain"] != "a" {
		t.Errorf("the settings are %v", now)
	}
}

func TestFilterRuleAccepts(t *testing.T) {
	for _, tt := range []struct {
		rule MikrotikItem
		want bool
	}{
		{MikrotikItem{"rule": "accept"}, true},
		{MikrotikItem{"rule": "accept;", "disabled": "false", "inactive": "false"}, true},
		{MikrotikItem{"rule": "if (dst in 192.0.2.0/24) {set distance +1; accept} else {reject}"}, true},
		{MikrotikItem{"rule": "jump other"}, true},
		{MikrotikItem{"rule": "accept", "disabled": "true", "inactive": "true"}, false},
		{MikrotikItem{"rule": "jump missing", "inactive": "true"}, false},
		{MikrotikItem{"rule": "reject"}, false},
		{MikrotikItem{"rule": "return"}, false},
		{MikrotikItem{"rule": "set distance 5"}, false},
		{MikrotikItem{"rule": ""}, false},
	} {
		if got := filterRuleAccepts(tt.rule); got != tt.want {
			t.Errorf("%v: %v, want %v", tt.rule, got, tt.want)
		}
	}
}
