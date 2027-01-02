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

	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// testChains has the settings and the rules of Terraform and of an artificial router.
type testChains struct {
	terraformCLI
	f *fakeRouter
}

func newTestChains(t *testing.T) testChains {
	wait := filterChainWait
	filterChainWait = 200 * time.Millisecond
	t.Cleanup(func() { filterChainWait = wait })
	return testChains{newTerraformCLI(t), testFakeRouter(t, &lifecycleRun{path: "/routing/settings", settings: true})}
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

// The addresses of the resources. ruleOf is followed by the name of a rule.
const ruleOf, settingsOfTest = "routeros_routing_filter_rule.", "routeros_routing_settings.test"

// each is an action of several resources, for terraformResult.does.
func each(action string, addresses ...string) (all []string) {
	for _, address := range addresses {
		all = append(all, action+" "+address)
	}
	return all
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
	c, rest := newTestChains(t), ruleOf+"rest"
	both := []string{"a: accept", "a: " + testGuestRule}
	stays := func(want ...string) {
		t.Helper()
		if got := c.rules(); !slices.Equal(got, want) || c.setting(nil)["dynamic-in-chain"] != "a" {
			t.Errorf("the router has the rules %q and the settings %v, want %q and the chain a", got, c.setting(nil), want)
		}
	}
	c.apply(example("a", "", "")).does(each("create", ruleOf+"guest", rest, settingsOfTest)...)
	stays(both...)
	c.planFails(example("b", "", "")).refuses(rest, "dynamic_in_chain in /routing/settings uses the chain", "this rule cannot go to the chain", "second apply")
	c.planFails(example("a", "", "  disabled = true\n")).refuses(rest, "after this change no rule that is on accepts a route there")
	c.plan(example("a", "  disabled = true\n", "")).does("update " + ruleOf + "guest")
	// The name is known only in the apply.
	later := "resource \"terraform_data\" \"later\" {\n  input = \"b\"\n}\n" + strings.Replace(example("b", "", ""), `"b"`, "terraform_data.later.output", 1)
	c.plan(later).does("create terraform_data.later", "update "+ruleOf+"guest", "update "+rest, "update "+settingsOfTest)
	c.applyFails(later).refuses(rest, "this rule cannot go to the chain")
	stays("a: accept", "b: "+testGuestRule) // That one accepts nothing, and could go.
	c.apply(example("a", "", "")).does("delete terraform_data.later", "update "+ruleOf+"guest")
	stays(both...)
	// A plan does not show the provider what Terraform alone wants to replace. For a delete, Terraform names no resource.
	c.applyFails(example("a", "", ""), tfexec.Replace(rest)).refuses("", "so it cannot be removed or replaced", "The rule is still there")
	stays(both...)
	// The way that the error names.
	old := strings.NewReplacer(`"guest"`, `"old_guest"`, `"rest"`, `"old_rest"`, "_rule.guest.", "_rule.old_guest.").Replace(
		testFilterRule("guest", `"a"`, testGuestRule, "") + testFilterRule("rest", "routeros_routing_filter_rule.guest.chain", "accept", ""))
	c.stateMv(ruleOf+"guest", ruleOf+"old_guest")
	c.stateMv(rest, ruleOf+"old_rest")
	c.apply(old+example("b", "", "")).does("create "+ruleOf+"guest", "create "+rest, "update "+settingsOfTest)
	c.apply(example("b", "", "")).does(each("delete", ruleOf+"old_guest", ruleOf+"old_rest")...)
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
			c.apply(two("")).does(each("create", ruleOf+"one", ruleOf+"two")...)
			c.setting(MikrotikItem{"connected-in-chain": "a"})
			c.plan(change)
			failed := c.applyFails(change)
			by := []string{ruleOf + "one", ruleOf + "two"} // Whichever comes last.
			if change == "" {
				by = []string{""} // For a delete, Terraform names no resource.
			}
			if len(failed.said) == 0 || !slices.Contains(by, failed.said[0].Address) {
				t.Fatalf("Terraform says %q, want an error about one of %q", failed.summaries(), by)
			}
			failed.refuses(failed.said[0].Address, "connected_in_chain in /routing/settings uses", "no rule that is on accepts a route there")
			if on := slices.DeleteFunc(c.rules(), func(r string) bool { return strings.HasPrefix(r, "off ") }); len(on) != 1 {
				t.Errorf("the router has the rules %q, want one that is on", c.rules())
			}
			c.setting(MikrotikItem{"connected-in-chain": ""})
			c.apply(change)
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
	c.apply(config).does(each("create", ruleOf+"rest", settingsOfTest)...)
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
	c.destroy(config).does(each("delete", ruleOf+"rest", settingsOfTest)...)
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
	c.apply(config).does(each("create", ruleOf+"rest", settingsOfTest)...)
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
	c.destroy(config).does(each("delete", ruleOf+"rest", settingsOfTest)...)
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
	c.applyFails(config).refuses(settingsOfTest, `connected_in_chain: the chain "in" would refuse every route: no rule that is on accepts a route there`, "Refer here to the rule that accepts the rest")
	if got := c.setting(nil)["connected-in-chain"]; got != "" {
		t.Errorf("the settings name the chain %q", got)
	}
	c.apply(config).does("create " + settingsOfTest)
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
	c.apply(settings("3")).does(each("create", ruleOf+"rest", settingsOfTest)...)
	for _, attribute := range []string{"connected_in_chain", "dynamic_in_chain"} {
		c.applyFails(settings("4\n  "+attribute+" = \"missing\"")).refuses(settingsOfTest, attribute+": the chain \"missing\" would refuse every route", "Refer here to the rule that accepts the rest")
		if now := c.setting(nil); now[SnakeToKebab(attribute)] != "" || now["check-gateway-ping-count"] != "3" {
			t.Errorf("%s: the settings are %v", attribute, now)
		}
		c.plan(settings("3")).does()
		c.applyFails(testFilterRule("no", `"no"`, "reject", "")+settings("4\n  "+attribute+" = routeros_routing_filter_rule.no.chain")).refuses(settingsOfTest, attribute+": the chain \"no\" would refuse every route: no rule that is on accepts a route there")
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
	c.apply(settings("3\n  dynamic_in_chain = "+testRestChain)).does("delete "+ruleOf+"no", "update "+settingsOfTest)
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
	c.apply(testJumps("sub", settings)).does(each("create", ruleOf+"sub", ruleOf+"jump", settingsOfTest)...)
	stays("in: jump sub", "sub: accept")
	const used = `connected_in_chain in /routing/settings uses the chain "in", and its rules jump to the chain "sub"`
	c.planFails(testJumps("sub2", settings)).refuses(ruleOf+"sub", used, `this rule cannot go to the chain "sub2"`, "or the rule that jumps there", "second apply")
	// The name is known only in the apply.
	later := "resource \"terraform_data\" \"later\" {\n  input = \"sub2\"\n}\n" + strings.Replace(testJumps("sub2", settings), `"sub2"`, "terraform_data.later.output", 1)
	c.plan(later).does("create terraform_data.later", "update "+ruleOf+"sub", "update "+ruleOf+"jump")
	c.applyFails(later).refuses(ruleOf+"sub", `this rule cannot go to the chain "sub2"`)
	stays("in: jump sub", "sub: accept")
	c.applyFails(testJumps("sub", settings), tfexec.Replace(ruleOf+"sub")).refuses("", used, "so it cannot be removed or replaced")
	alone := testFilterRule("jump", `"in"`, "jump sub", "") + settings
	c.applyFails(alone).refuses("", used, `the rule "jump sub" of the chain "in" jumps to the chain "sub", which has no rule that is on`, "The rule is still there")
	stays("in: jump sub", "sub: accept")
	// The way that the error names: a new chain next to the old one, and the jump to it.
	old := testFilterRule("sub", `"sub"`, "accept", "")
	next := testFilterRule("sub2", `"sub2"`, "accept", "") + testFilterRule("jump", `"in"`, "jump ${routeros_routing_filter_rule.sub2.chain}", "") + settings
	c.apply(old+next).does("delete terraform_data.later", "create "+ruleOf+"sub2", "update "+ruleOf+"jump")
	c.apply(next).does("delete " + ruleOf + "sub")
	stays("in: jump sub2", "sub2: accept")
	// The plan allows a jump to a chain that can come first, and the apply asks.
	wrong := strings.Replace(next, "jump ${routeros_routing_filter_rule.sub2.chain}", "jump missing", 1)
	c.plan(wrong).does("update " + ruleOf + "jump")
	c.applyFails(wrong).refuses(ruleOf+"jump", `the rule "jump missing" of the chain "in" jumps to the chain "missing", which has no rule that is on`)
	more := testFilterRule("more", `"sub2"`, "jump missing", "")
	c.applyFails(next+more).refuses(ruleOf+"more", `"jump missing" of the chain "sub2"`, "Nothing was changed")
	stays("in: jump sub2", "sub2: accept")
	c.apply(next + testFilterRule("more", `"sub2"`, "jump missing", "  disabled = true\n")).does("create " + ruleOf + "more")
	c.applyFails(next+testFilterRule("more", `"sub2"`, "jump missing", "  disabled = false\n")).refuses(ruleOf+"more", `"jump missing" of the chain "sub2"`)
	c.apply(next+testFilterRule("end", `"missing"`, "return", "")+testFilterRule("more", `"sub2"`, "jump ${routeros_routing_filter_rule.end.chain}", "  disabled = false\n")).does("create "+ruleOf+"end", "update "+ruleOf+"more")
	c.destroy(next).does(each("delete", ruleOf+"sub2", ruleOf+"jump", ruleOf+"end", ruleOf+"more", settingsOfTest)...)
}

// What a plan may let through, and what it refuses, by the text of a rule and by a move.
func TestFilterChainText(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c, rest := newTestChains(t), ruleOf+"rest"
	rules := func(guest, rest, text, more string) string {
		return testFilterRule("guest", `"`+guest+`"`, testGuestRule, "") + testFilterRule("rest", `"`+rest+`"`, text, more)
	}
	c.apply(rules("a", "a", "accept", "")).does(each("create", ruleOf+"guest", rest)...)
	c.plan(rules("b", "b", "reject", "  disabled = true\n")).does(each("update", ruleOf+"guest", rest)...) // No setting uses the chain.
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.planFails(rules("a", "a", "reject", "")).refuses(rest, "after this change no rule that is on accepts a route there")
	c.planFails(rules("a", "a", "set comment \\\"we accept all\\\"", "")).refuses(rest, "no rule that is on accepts a route there")
	c.plan(rules("a", "a", "jump later", "")).does("update " + rest)
	c.planFails(rules("b", "b", "accept", "")).refuses(rest, `this rule cannot go to the chain "b"`)
	c.apply(rules("b", "a", "accept", "")).does("update " + ruleOf + "guest") // The other rule accepts the rest.
	if got := c.rules(); !slices.Equal(got, []string{"a: accept", "b: " + testGuestRule}) {
		t.Errorf("the router has the rules %q", got)
	}
	later := "resource \"terraform_data\" \"later\" {\n  input = \"reject\"\n}\n" + strings.Replace(rules("b", "a", "LATER", ""), `"LATER"`, "terraform_data.later.output", 1)
	c.applyFails(later).refuses(rest, "no rule that is on accepts a route there")
	// A rule that is off is not in use, and goes where it wants.
	c.setting(MikrotikItem{"dynamic-in-chain": ""})
	c.apply(rules("b", "a", "accept", "  disabled = true\n"))
	c.apply(testFilterRule("more", `"a"`, "accept", "") + rules("b", "a", "accept", "  disabled = true\n")).does("create " + ruleOf + "more")
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.apply(testFilterRule("more", `"a"`, "accept", "") + rules("b", "c", "accept", "  disabled = true\n")).does("update " + rest)
}

// What a plan leaves alone, by the rules in the chain a, which is in use. One in another chain is "b".
func TestFilterChainPlans(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	for _, tt := range []struct {
		name, before, after string
		set                 MikrotikItem // What the router says about the rule that is off.
		refused             string       // Without one, the plan changes the first rule.
	}{
		{name: "another text in a chain that refuses every route", before: "a: reject", after: "a: return"},
		{name: "a repair of one of two", before: "a: jump no | a: jump missing", after: "a: accept | a: jump missing"},
		{name: "a rule leaves a chain that refuses every route", before: "a: accept | a: jump missing", after: "b: accept | a: jump missing"},
		{name: "one of two that accept", before: "a: accept | a: accept", after: "b: accept | a: accept", refused: `this rule cannot go to the chain "b"`},
		{name: "one that is off goes on", before: "-a: accept | a: accept", after: "a: accept | a: accept", set: MikrotikItem{"inactive": "true"}},
		{name: "a jump that is off", before: "b: accept | -a: jump b | a: accept", after: "c: accept | -a: jump b | a: accept"},
		{name: "a list gets a rule before the last", before: "a: accept", after: "a: reject | a: accept", refused: "first add a second rule at the end"},
		{name: "after a second one at the end", before: "a: accept | a: accept", after: "a: reject | a: accept"},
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
			c.apply(config(tt.before))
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
			if tt.refused != "" {
				c.planFails(config(tt.after)).refuses(ruleOf+"r0", tt.refused)
			} else {
				c.plan(config(tt.after)).does("update " + ruleOf + "r0")
			}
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
	c.apply(config("one", "b")).does(each("create", ruleOf+"a", ruleOf+"b")...)
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.plan(config("one", "b")).does()
	before := all
	c.plan(config("one", "b")).does()
	if settings != 0 {
		t.Errorf("%d requests for the settings without a change", settings)
	}
	without := all - before
	func() { // Somebody else changes a chain in use.
		writesFilterRule.Lock()
		defer writesFilterRule.Unlock()
		c.apply(config("two", "b")).does("update " + ruleOf + "a")
	}()
	if settings != 0 {
		t.Errorf("%d requests for the settings with a new comment", settings)
	}
	before = all
	c.plan(config("two", "c")).does("update " + ruleOf + "b")
	if settings != 1 || all-before != without+1 {
		t.Errorf("%d requests for the settings and %d for the rules, want one more of each", settings, all-before-without)
	}
	func() { // And this one is in no chain in use.
		writesFilterRule.RLock()
		defer writesFilterRule.RUnlock()
		c.apply(config("two", "c")).does("update " + ruleOf + "b")
	}()
}

// A refused change does not get into the state, also without safe_mode, which keeps the old one by itself.
func TestFilterRuleRefusedState(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	c := newTestChains(t)
	c.apply(testFilterRule("a", `"a"`, "accept", "")).does("create " + ruleOf + "a")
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

// A removed disabled = true turns the rule on, so it is judged as one that is: in the plan, and again in the apply, where a
// chain that the plan let pass may still be missing. Without a record of the line the rule stays off, and is no reason.
func TestFilterChainRemovedDisabled(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	config := func(rule, more string) string {
		return testFilterRule("rest", `"a"`, "accept", "") + testFilterRule("off", `"a"`, rule, more)
	}
	c, rest, off := newTestChains(t), ruleOf+"rest", ruleOf+"off"
	stays := func(want ...string) {
		t.Helper()
		if got := c.rules(); !slices.Equal(got, want) {
			t.Errorf("the router has the rules %q, want %q", got, want)
		}
	}
	const turnedOff = "  disabled = true\n"
	c.apply(config("jump nowhere", turnedOff)).does(each("create", rest, off)...)
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.plan(config("jump nowhere", "")).does("update "+off).warns(off, "goes on") // The chain can come in the same apply.
	c.applyFails(config("jump nowhere", "")).errors().refuses(off, "after this change the rule")
	stays("a: accept", "off a: jump nowhere")
	c.apply(config("return", turnedOff)).does("update " + off)
	c.apply(config("return", "")).does("update "+off).warns(off, "goes on", "decides about routes again")
	stays("a: accept", "a: return")

	// One that RouterOS cannot use is refused in the plan already.
	c.apply(config(" ", turnedOff)).does("update " + off)
	c.planFails(config(" ", "")).errors().refuses(off, "RouterOS cannot use the rule")

	// Turned off by hand, and never in the configuration.
	c = newTestChains(t)
	c.apply(config("jump nowhere", turnedOff))
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	id := c.resource(off).AttributeValues["id"].(string)
	c.stateRm(off)
	c.imports(config("jump nowhere", ""), off, id)
	c.apply(config("jump nowhere", "  comment = \"x\"\n")).does("update " + off)
	stays("a: accept", "off a: jump nowhere")
	c.apply(config("jump elsewhere", "  comment = \"x\"\n")).does("update " + off)
	stays("a: accept", "off a: jump elsewhere")
	c.applyFails(config("jump elsewhere", "  disabled = false\n")).refuses(off, "after this change the rule")

	// The last rule that accepts a route, which is on, keeps its value, too.
	c = newTestChains(t)
	c.apply(testFilterRule("rest", `"a"`, "accept", "  disabled = false\n")).does("create " + rest)
	c.setting(MikrotikItem{"dynamic-in-chain": "a"})
	c.apply(testFilterRule("rest", `"a"`, "accept", "  comment = \"x\"\n")).does("update " + rest)
	stays("a: accept")
}
