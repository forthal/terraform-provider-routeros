package routeros

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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
	c.want(example("a", "", "  disabled = true\n"), "!plan", "after this change no rule that is on accepts a route there")
	c.want(example("a", "  disabled = true\n", ""), "plan", "1 to change")
	// The name is known only in the apply.
	later := "resource \"terraform_data\" \"later\" {\n  input = \"b\"\n}\n" + strings.Replace(example("b", "", ""), `"b"`, "terraform_data.later.output", 1)
	c.want(later, "plan", "1 to add, 3 to change")
	c.want(later, "!apply -auto-approve", "this rule cannot go to the chain")
	stays("a: accept", "b: "+testGuestRule) // That one accepts nothing, and could go.
	c.want(example("a", "", ""), "apply -auto-approve", "1 changed")
	stays(both...)
	// A plan does not show the provider what Terraform alone wants to replace.
	c.want(example("a", "", ""), "!apply -auto-approve -replace=routeros_routing_filter_rule.rest", "so it cannot be removed or replaced", "The rule is still there")
	stays(both...)
	// The way that the error names.
	old := strings.NewReplacer(`"guest"`, `"old_guest"`, `"rest"`, `"old_rest"`, "_rule.guest.", "_rule.old_guest.").Replace(
		testFilterRule("guest", `"a"`, testGuestRule, "") + testFilterRule("rest", "routeros_routing_filter_rule.guest.chain", "accept", ""))
	c.want(example("a", "", ""), "state mv routeros_routing_filter_rule.guest routeros_routing_filter_rule.old_guest")
	c.want(example("a", "", ""), "state mv routeros_routing_filter_rule.rest routeros_routing_filter_rule.old_rest")
	c.want(old+example("b", "", ""), "apply -auto-approve", "2 added, 1 changed, 0 destroyed")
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
			c.want(change, "!apply -auto-approve", "connected_in_chain in /routing/settings uses", "no rule that is on accepts a route there")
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
	filterChainWait = 10 * time.Second
	config := testFilterRule("rest", `"a"`, "accept", "") + testRoutingSettings("  check_gateway_ping_count = 4")
	c.want(config, "apply -auto-approve", "2 added")
	c.setting(MikrotikItem{"connected-in-chain": "a", "dynamic-in-chain": "a"})
	// The settings go only after the rule was refused: it asks twice each time, so the third question is from another try.
	asked, held := 0, false
	c.f.broken = func(method, path string, sent MikrotikItem) bool {
		if _, ok := sent["connected-in-chain"]; ok && method == http.MethodPost {
			held = true
			for end := time.Now().Add(filterChainWait / 2); asked < 3 && time.Now().Before(end); {
				c.f.mu.Unlock() // The router answers the others meanwhile.
				time.Sleep(10 * time.Millisecond)
				c.f.mu.Lock()
			}
		} else if held && method == http.MethodGet && path == "/routing/settings" {
			asked++
		}
		return false
	}
	c.want(config, "destroy -auto-approve", "2 destroyed")
	if asked < 3 {
		t.Errorf("the rule asked %d times for the settings, want it to try again", asked)
	}
	if now := c.setting(nil); len(c.rules()) != 0 || now["connected-in-chain"] != "" || now["dynamic-in-chain"] != "" {
		t.Errorf("the router has the rules %q and the settings %v", c.rules(), now)
	}
}

// The settings refer to the first rule, so Terraform writes them before the one that accepts the rest. The first apply says
// so, and with all rules there the second one goes on.
func TestRoutingSettingsFirstRule(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	config, last := testFilterRule("guest", `"in"`, "reject", ""), "guest"
	for _, name := range []string{"more1", "more2", "more3", "more4", "rest"} {
		rule := "reject"
		if name == "rest" {
			rule = "accept"
		}
		config += testFilterRule(name, "routeros_routing_filter_rule."+last+".chain", rule, "")
		last = name
	}
	config += testRoutingSettings("  connected_in_chain = routeros_routing_filter_rule.guest.chain")
	c.want(config, "!apply -auto-approve", `connected_in_chain: the chain "in" would refuse every route: no rule that is on accepts a route there`,
		"Refer here to the rule that accepts the rest")
	if got := c.setting(nil)["connected-in-chain"]; got != "" {
		t.Errorf("the settings name the chain %q", got)
	}
	c.want(config, "apply -auto-approve", "1 added")
	if got := c.setting(nil)["connected-in-chain"]; got != "in" {
		t.Errorf("the settings name the chain %q, want in", got)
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
		c.want(settings("4\n  "+attribute+" = \"missing\""), "!apply -auto-approve", attribute+": the chain \"missing\" would refuse every route", "Refer here to the rule that accepts the rest")
		if now := c.setting(nil); now[SnakeToKebab(attribute)] != "" || now["check-gateway-ping-count"] != "3" {
			t.Errorf("%s: the settings are %v", attribute, now)
		}
		c.want(settings("3"), "plan", "No changes")
		c.want(testFilterRule("no", `"no"`, "reject", "")+settings("4\n  "+attribute+" = routeros_routing_filter_rule.no.chain"), "!apply -auto-approve",
			attribute+": the chain \"no\" would refuse every route: no rule that is on accepts a route there")
		if now := c.setting(nil); now[SnakeToKebab(attribute)] != "" || now["check-gateway-ping-count"] != "3" {
			t.Errorf("%s: the settings are %v", attribute, now)
		}
	}
	alone := false // No rule goes between the question and the write.
	c.f.broken = func(method, path string, sent MikrotikItem) bool {
		if sent["dynamic-in-chain"] != "" {
			alone = !writesFilterRule.TryRLock()
			if !alone {
				writesFilterRule.RUnlock()
			}
		}
		return false
	}
	c.want(settings("3\n  dynamic_in_chain = "+testRestChain), "apply -auto-approve", "1 changed")
	if !alone {
		t.Error("a rule can change while the settings get its chain")
	}
	if now := c.setting(nil); now["dynamic-in-chain"] != "a" {
		t.Errorf("the settings are %v", now)
	}
}

func testJumps(sub, more string) string {
	return testFilterRule("sub", `"`+sub+`"`, "accept", "") +
		testFilterRule("jump", `"in"`, "jump ${routeros_routing_filter_rule.sub.chain}", "") + more
}

// A chain is in use, too, when a rule of a chain in use jumps to it. Terraform changes the rule there before the jump.
func TestFilterChainJumps(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	settings := testRoutingSettings("  connected_in_chain = routeros_routing_filter_rule.jump.chain")
	stays := func(want ...string) {
		t.Helper()
		if got := c.rules(); !slices.Equal(got, want) || c.setting(nil)["connected-in-chain"] != "in" {
			t.Errorf("the router has the rules %q and the settings %v, want %q", got, c.setting(nil), want)
		}
	}
	c.want(testJumps("sub", settings), "apply -auto-approve", "3 added")
	stays("in: jump sub", "sub: accept")
	const used = `connected_in_chain in /routing/settings uses the chain "in", and its rules jump to the chain "sub"`
	c.want(testJumps("sub2", settings), "!plan", used, `this rule cannot go to the chain "sub2"`, "or the rule that jumps there", "second apply")
	// The name is known only in the apply.
	later := "resource \"terraform_data\" \"later\" {\n  input = \"sub2\"\n}\n" + strings.Replace(testJumps("sub2", settings), `"sub2"`, "terraform_data.later.output", 1)
	c.want(later, "plan", "1 to add")
	c.want(later, "!apply -auto-approve", `this rule cannot go to the chain "sub2"`)
	stays("in: jump sub", "sub: accept")
	c.want(testJumps("sub", settings), "!apply -auto-approve -replace=routeros_routing_filter_rule.sub", used, "so it cannot be removed or replaced")
	alone := testFilterRule("jump", `"in"`, "jump sub", "") + settings
	c.want(alone, "!apply -auto-approve", used, `the rule "jump sub" of the chain "in" jumps to the chain "sub", which has no rule that is on`, "The rule is still there")
	stays("in: jump sub", "sub: accept")
	// The way that the error names: a new chain next to the old one, and the jump to it.
	old := testFilterRule("sub", `"sub"`, "accept", "")
	next := testFilterRule("sub2", `"sub2"`, "accept", "") + testFilterRule("jump", `"in"`, "jump ${routeros_routing_filter_rule.sub2.chain}", "") + settings
	c.want(old+next, "apply -auto-approve", "1 added, 1 changed")
	c.want(next, "apply -auto-approve", "1 destroyed")
	stays("in: jump sub2", "sub2: accept")
	// The plan allows a jump to a chain that can come first, and the apply asks.
	wrong := strings.Replace(next, "jump ${routeros_routing_filter_rule.sub2.chain}", "jump missing", 1)
	c.want(wrong, "plan", "1 to change")
	c.want(wrong, "!apply -auto-approve", `the rule "jump missing" of the chain "in" jumps to the chain "missing", which has no rule that is on`)
	more := testFilterRule("more", `"sub2"`, "jump missing", "")
	c.want(next+more, "!apply -auto-approve", `"jump missing" of the chain "sub2"`, "Nothing was changed")
	stays("in: jump sub2", "sub2: accept")
	c.want(next+testFilterRule("more", `"sub2"`, "jump missing", "  disabled = true\n"), "apply -auto-approve", "1 added")
	c.want(next+testFilterRule("more", `"sub2"`, "jump missing", "  disabled = false\n"), "!apply -auto-approve", `"jump missing" of the chain "sub2"`)
	c.want(next+testFilterRule("end", `"missing"`, "return", "")+testFilterRule("more", `"sub2"`, "jump ${routeros_routing_filter_rule.end.chain}", "  disabled = false\n"), "apply -auto-approve", "1 added, 1 changed")
	c.want(next, "destroy -auto-approve", "5 destroyed")
}

// What a plan may let through, and what it refuses, by the text of a rule and by a move.
func TestFilterChainText(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	rules := func(guest, rest, text, more string) string {
		return testFilterRule("guest", `"`+guest+`"`, testGuestRule, "") + testFilterRule("rest", `"`+rest+`"`, text, more)
	}
	c.want(rules("a", "a", "accept", ""), "apply -auto-approve", "2 added")
	c.want(rules("b", "b", "reject", "  disabled = true\n"), "plan", "2 to change") // No setting uses the chain.
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.want(rules("a", "a", "reject", ""), "!plan", "after this change no rule that is on accepts a route there")
	c.want(rules("a", "a", "set comment \\\"we accept all\\\"", ""), "!plan", "no rule that is on accepts a route there")
	c.want(rules("a", "a", "jump later", ""), "plan", "1 to change")
	c.want(rules("b", "b", "accept", ""), "!plan", `this rule cannot go to the chain "b"`)
	c.want(rules("b", "a", "accept", ""), "apply -auto-approve", "1 changed") // The other rule accepts the rest.
	if got := c.rules(); !slices.Equal(got, []string{"a: accept", "b: " + testGuestRule}) {
		t.Errorf("the router has the rules %q", got)
	}
	later := "resource \"terraform_data\" \"later\" {\n  input = \"reject\"\n}\n" + strings.Replace(rules("b", "a", "LATER", ""), `"LATER"`, "terraform_data.later.output", 1)
	c.want(later, "!apply -auto-approve", "no rule that is on accepts a route there")
	// A rule that is off is not in use, and goes where it wants.
	c.setting(MikrotikItem{"dynamic-in-chain": ""})
	c.want(rules("b", "a", "accept", "  disabled = true\n"), "apply -auto-approve")
	c.want(testFilterRule("more", `"a"`, "accept", "")+rules("b", "a", "accept", "  disabled = true\n"), "apply -auto-approve", "1 added")
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.want(testFilterRule("more", `"a"`, "accept", "")+rules("b", "c", "accept", "  disabled = true\n"), "apply -auto-approve", "1 changed")
}

// What a plan leaves alone, by the rules in the chain a, which is in use. One in another chain is "b".
func TestFilterChainPlans(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	for _, tt := range []struct {
		name, before, after string
		set                 MikrotikItem // What the router says about the rule that is off.
		want                string
	}{
		{name: "another text in a chain that refuses every route", before: "a: reject", after: "a: return", want: "1 to change"},
		{name: "a repair of one of two", before: "a: jump no | a: jump missing", after: "a: accept | a: jump missing", want: "1 to change"},
		{name: "a rule leaves a chain that refuses every route", before: "a: accept | a: jump missing", after: "b: accept | a: jump missing", want: "1 to change"},
		{name: "one of two that accept", before: "a: accept | a: accept", after: "b: accept | a: accept", want: `this rule cannot go to the chain "b"`},
		{name: "one that is off goes on", before: "-a: accept | a: accept", after: "a: accept | a: accept", set: MikrotikItem{"inactive": "true"}, want: "1 to change"},
		{name: "a jump that is off", before: "b: accept | -a: jump b | a: accept", after: "c: accept | -a: jump b | a: accept", want: "1 to change"},
		{name: "a list gets a rule before the last", before: "a: accept", after: "a: reject | a: accept", want: "first add a second rule at the end"},
		{name: "after a second one at the end", before: "a: accept | a: accept", after: "a: reject | a: accept", want: "1 to change"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestChains(t)
			config := func(rules string) (all string) {
				for i, text := range strings.Split(rules, " | ") {
					text, off := strings.CutPrefix(text, "-")
					chain, rule, _ := strings.Cut(text, ": ")
					all += testFilterRule(fmt.Sprintf("r%d", i), `"`+chain+`"`, rule, fmt.Sprintf("  disabled = %v\n", off))
				}
				return all
			}
			c.want(config(tt.before), "apply -auto-approve")
			c.setting(MikrotikItem{"connected-in-chain": "a"})
			if tt.set != nil {
				c.f.mu.Lock()
				for _, r := range c.f.menus["/routing/filter/rule"] {
					if BoolFromMikrotikJSON(r["disabled"]) {
						r.set(tt.set)
					}
				}
				c.f.mu.Unlock()
			}
			command := "plan"
			if tt.want != "1 to change" {
				command = "!plan"
			}
			c.want(config(tt.after), command, tt.want)
		})
	}
}

// A plan without a change asks nothing, and a change waits for another one only in a chain in use.
func TestFilterChainRequests(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	config := func(comment, chain string) string {
		return testFilterRule("a", `"a"`, "accept", "  comment = \""+comment+"\"\n") + testFilterRule("b", `"`+chain+`"`, "accept", "")
	}
	settings, all := 0, 0
	c.f.broken = func(method, path string, _ MikrotikItem) bool {
		if method == http.MethodGet && path == "/routing/settings" {
			settings++
		}
		if method == http.MethodGet && path == "/routing/filter/rule" {
			all++
		}
		return false
	}
	c.want(config("one", "b"), "apply -auto-approve", "2 added")
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.want(config("one", "b"), "plan", "No changes")
	before := all
	c.want(config("one", "b"), "plan", "No changes")
	if settings != 0 {
		t.Errorf("%d requests for the settings without a change", settings)
	}
	without := all - before
	func() { // Somebody else changes a chain in use.
		writesFilterRule.Lock()
		defer writesFilterRule.Unlock()
		c.want(config("two", "b"), "apply -auto-approve", "1 changed")
	}()
	if settings != 0 {
		t.Errorf("%d requests for the settings with a new comment", settings)
	}
	before = all
	c.want(config("two", "c"), "plan", "1 to change")
	if settings != 1 || all-before != without+1 {
		t.Errorf("%d requests for the settings and %d for the rules, want one more of each", settings, all-before-without)
	}
	func() { // And this one is in no chain in use.
		writesFilterRule.RLock()
		defer writesFilterRule.RUnlock()
		c.want(config("two", "c"), "apply -auto-approve", "1 changed")
	}()
}

// A refused change does not get into the state, also without safe_mode, which keeps the old one by itself.
func TestFilterRuleRefusedState(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	c.want(testFilterRule("a", `"a"`, "accept", ""), "apply -auto-approve", "1 added")
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	client, done, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	r := ResourceRoutingFilterRule()
	state := &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "chain": "a", "rule": "accept"}}
	diff := &terraform.InstanceDiff{Attributes: map[string]*terraform.ResourceAttrDiff{"rule": {Old: "accept", New: "reject"}}}
	after, diags := r.Apply(t.Context(), state, diff, client)
	if !diags.HasError() || after == nil || after.Attributes["rule"] != "accept" {
		t.Errorf("the state is %v with %v, want the rule accept and an error", after, diags)
	}
}

type noRoutingSettings struct{ Client }

func (noRoutingSettings) GetTransport() TransportType { return TransportAPI }
func (noRoutingSettings) SendRequest(crudMethod, *URL, MikrotikItem, any) error {
	return errors.New("from RouterOS device: no such command prefix")
}

// Without the menu no chain is in use. Another error is one: nobody knows then.
func TestFilterChainsWithoutSettings(t *testing.T) {
	if f, err := readFilterChains(noRoutingSettings{}); err != nil || f.uses("a") != "" {
		t.Errorf("got %v and %v, want no chain in use", f, err)
	}
}

// What RouterOS 7.24.8, 7.25.3 and 7.26rc4 do with a default route, by the rules. One with "-" is off.
func TestFilterChainFault(t *testing.T) {
	for _, tt := range []struct {
		rules string
		want  string // Empty: the route is there.
	}{
		{"in: accept", ""},
		{"in: if (dst in 192.0.2.0/24) {set distance +1; accept} else {reject}", ""},
		{"in: jump sub | sub: accept", ""},
		{"in: jump  sub; | sub: accept", ""},
		{"in: jump sub | in: accept | sub: return", ""},
		{"in: jump sub | in: accept | sub: set distance 5", ""},
		{"-in: jump missing | in: accept", ""},
		{"in: reject", "no rule that is on accepts"},
		{"in: jump accept | accept: reject", "no rule that is on accepts"},
		{"in: jump accept; accept | accept: return", ""},
		{"in: return", "no rule that is on accepts"},
		{"in: set distance 5", "no rule that is on accepts"},
		{"-in: accept", "no rule that is on accepts"},
		{"in: jump sub | sub: if (dst in 192.0.2.0/24) {reject}", "no rule that is on accepts"},
		{"in: | in: accept", "cannot use the rule"},
		{"in: jump missing | in: accept", `"jump missing" of the chain "in" jumps to the chain "missing"`},
		{"in: accept | in: jump missing", `jumps to the chain "missing"`},
		{"in: jump sub | in: accept | -sub: accept", `jumps to the chain "sub"`},
		{"in: if (dst in 192.0.2.0/24) {jump missing} else {accept}", `jumps to the chain "missing"`},
		{"in: jump a | in: accept | a: jump b | b: jump missing | b: accept", `"jump missing" of the chain "b"`},
		// RouterOS refuses the last rule of a loop, and the provider only has to come to an end.
		{"in: jump in | in: accept", ""},
		{"in: jump a | a: jump b | b: jump a", "no rule that is on accepts"},
		{"in: jump a | a: jump b | b: jump in | b: accept", ""},
	} {
		var rules []MikrotikItem
		for _, text := range strings.Split(tt.rules, " | ") {
			text, off := strings.CutPrefix(text, "-")
			chain, rule, _ := strings.Cut(text, ":")
			rules = append(rules, MikrotikItem{"chain": chain, "rule": strings.TrimSpace(rule), "disabled": BoolToMikrotikJSON(off)})
		}
		if got := filterChainFault("in", rules, ""); (got == "") != (tt.want == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.rules, got, tt.want)
		}
	}
	if got := filterChainFault("in", []MikrotikItem{{"chain": "in", "rule": "accept", "inactive": "true"}}, ""); !strings.Contains(got, "cannot use") {
		t.Errorf("inactive: %q", got)
	}
}

// A removed disabled leaves the rule as it is. The apply has no value for it then, and the check must not take the rule
// for one that is on.
func TestFilterChainRemovedDisabled(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	config := func(more string) string {
		return testFilterRule("rest", `"a"`, "accept", "") + testFilterRule("off", `"a"`, "jump nowhere", more)
	}
	c := newTestChains(t)
	c.want(config("  disabled = true\n"), "apply -auto-approve", "2 added")
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	stays := func(want ...string) {
		t.Helper()
		if got := c.rules(); !slices.Equal(got, want) {
			t.Errorf("the router has the rules %q, want %q", got, want)
		}
	}
	c.want(config(""), "plan", "No changes")
	c.want(config("  comment = \"x\"\n"), "apply -auto-approve", "1 changed")
	stays("a: accept", "off a: jump nowhere")
	c.want(strings.Replace(config("  comment = \"x\"\n"), "nowhere", "elsewhere", 1), "apply -auto-approve", "1 changed")
	stays("a: accept", "off a: jump elsewhere")
	c.want(config("  disabled = false\n"), "!apply -auto-approve", "after this change the rule")
	stays("a: accept", "off a: jump elsewhere")

	// The last rule that accepts a route, which is on, keeps its value, too.
	c = newTestChains(t)
	c.want(testFilterRule("rest", `"a"`, "accept", "  disabled = false\n"), "apply -auto-approve", "1 added")
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.want(testFilterRule("rest", `"a"`, "accept", "  comment = \"x\"\n"), "apply -auto-approve", "1 changed")
	stays("a: accept")
}
