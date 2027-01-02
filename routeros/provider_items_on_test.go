package routeros

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
)

// testSwitched has the items of one menu on an artificial router.
type testSwitched struct {
	terraformCLI
	f    *fakeRouter
	menu string
	host string
}

func newTestSwitched(t *testing.T, menu string) testSwitched {
	f := testFakeRouter(t, &lifecycleRun{path: menu})
	return testSwitched{newTerraformCLI(t), f, menu, strings.TrimPrefix(os.Getenv("ROS_HOSTURL"), "http://")}
}

// off tells whether the item with these values is off, and byHand changes it as somebody else would.
func (s testSwitched) off(of MikrotikItem) bool {
	s.t.Helper()
	return BoolFromMikrotikJSON(s.item(of)["disabled"])
}

func (s testSwitched) byHand(of, change MikrotikItem) {
	s.t.Helper()
	item := s.item(of)
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	item.set(change)
}

func (s testSwitched) item(of MikrotikItem) MikrotikItem {
	s.t.Helper()
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	for _, item := range s.f.menus[s.menu] {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(of)), func(name string) bool { return item[name] != of[name] }) {
			return item
		}
	}
	s.t.Fatalf("no item of %s has %v", s.menu, of)
	return nil
}

func testFirewallRule(name, lines string) string {
	return fmt.Sprintf("resource \"routeros_ip_firewall_filter\" %q {\n  chain = \"input\"\n  action = \"accept\"\n  %s\n}\n", name, lines)
}

// A removed disabled = true turns the item on. The plan shows it, and warns with the item and the router. What the
// configuration never had, and what somebody has switched since, stays.
func TestItemGoesOn(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test = "routeros_ip_firewall_filter.test"
	s, rule := newTestSwitched(t, "/ip/firewall/filter"), MikrotikItem{"chain": "input"}
	config := func(lines string) string { return testFirewallRule("test", "comment = \"remote access\"\n  "+lines) }
	wantOff := func(want bool) {
		t.Helper()
		if got := s.off(rule); got != want {
			t.Errorf("the rule is off: %v, want %v", got, want)
		}
	}
	const with, without = "disabled = true", ""
	s.apply(config(with)).does("create " + test).quiet()
	wantOff(true)
	warning := []string{`The filter rule "remote access" (` + s.item(rule)[".id"] + ") of " + s.host + " goes on: disabled was removed from this routeros_ip_firewall_filter",
		"lets traffic through again", "put this line into the resource: disabled = true", "safe_mode"}
	s.plan(config(without)).does("update "+test).warns(test, warning...).changes(test, planned{"disabled": {true, false}})
	s.plan(config(with)).does().quiet() // The line is back: nothing happens.
	s.plan(config("disabled = false")).does("update " + test).quiet()
	s.plan(config("lifecycle { ignore_changes = [disabled] }")).does().quiet()
	s.apply(config("log = true\n  lifecycle { ignore_changes = [disabled] }")).does("update " + test).quiet()
	wantOff(true)
	s.apply(config(with))
	s.apply(config(without)).does("update "+test).warns(test, warning...)
	wantOff(false)
	s.plan(config(without)).does().quiet()

	// Somebody turns it off, and no line was ever there since.
	s.byHand(rule, MikrotikItem{"disabled": "true"})
	s.plan(config(without)).does().quiet()
	s.apply(config("log = true")).does("update " + test).quiet()
	wantOff(true)

	// The line had it on, and somebody has turned it off since.
	s.apply(config("disabled = false")).does("update " + test).quiet()
	s.byHand(rule, MikrotikItem{"disabled": "true"})
	s.plan(config(without)).does().quiet()

	// The line had it off, and somebody has turned it on, and off again.
	s.apply(config(with))
	s.byHand(rule, MikrotikItem{"disabled": "false"})
	s.refresh(config(with))
	s.byHand(rule, MikrotikItem{"disabled": "true"})
	s.plan(config(without)).does().quiet()

	// Nobody knows whether an import had the line, also in its first apply.
	id := s.item(rule)[".id"]
	s.stateRm(test)
	s.imports(config(without), test, id)
	s.plan(config(without)).omits("goes on")
	s.apply(testFirewallRule("test", "comment = \"other\"")).does("update " + test).omits("goes on")
	wantOff(true)
}

// Terraform shows only one of several warnings with the same summary. Each item that goes on is named, also where they have
// the same comment.
func TestItemsGoOn(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	s := newTestSwitched(t, "/ip/firewall/filter")
	config := func(line string) (all string) {
		for _, name := range []string{"a", "b", "c"} {
			all += testFirewallRule(name, "comment = \"vpn\"\n  "+line)
		}
		return all
	}
	rules := []string{"routeros_ip_firewall_filter.a", "routeros_ip_firewall_filter.b", "routeros_ip_firewall_filter.c"}
	s.apply(config("disabled = true")).does(each("create", rules...)...)
	plan := s.plan(config("")).does(each("update", rules...)...)
	plan.split(3)
	for _, rule := range rules {
		plan.about(rule).warns(rule, "goes on")
	}
}

// A value that turns out to be null is a removed line, in the plan or only in the apply.
func TestItemGoesOnForNull(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, it = "routeros_ip_firewall_filter.test", "terraform_data.it"
	s, rule := newTestSwitched(t, "/ip/firewall/filter"), MikrotikItem{"chain": "input"}
	null := func(v string) string {
		return fmt.Sprintf("variable \"off\" {\n  type = bool\n  default = %s\n}\n", v) + testFirewallRule("test", "disabled = var.off")
	}
	s.apply(null("true")).does("create " + test)
	s.plan(null("null")).does("update "+test).warns(test, "goes on")

	late := func(v string) string {
		return fmt.Sprintf("resource \"terraform_data\" \"it\" {\n  input = %q\n}\n", v) +
			testFirewallRule("test", "disabled = terraform_data.it.output == \"off\" ? true : null")
	}
	s.apply(late("off")).does("create " + it)
	s.plan(late("on")).does("update "+it, "update "+test).quiet().changes(test, planned{"disabled": {true, unknownValue}})
	s.apply(late("on")).does("update "+it, "update "+test).warns(test, "goes on", "lets traffic through again")
	if s.off(rule) {
		t.Error("the rule is off")
	}
}

// Release 2.24.0 records the line, and says that nothing changes when it is gone. The first plan of a later release turns
// the item on, also without another change of the configuration. Without the value of a new item, the provider does what
// 2.24.0 does. An apply of 2.24.0 that changed the resource after that has taken the line out of the record.
func TestItemGoesOnAfterUpdate(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test = "routeros_ip_firewall_filter.test"
	for _, changed := range []bool{false, true} {
		s := newTestSwitched(t, "/ip/firewall/filter")
		now := generatedNewValues
		generatedNewValues = map[string]map[string][]string{}
		defer func() { generatedNewValues = now }()
		old := s.with(NewProviderServer)
		old.apply(testFirewallRule("test", "disabled = true")).does("create " + test)
		without := testFirewallRule("test", "")
		old.apply(without).does().quiet()
		if changed {
			without = testFirewallRule("test", "comment = \"a\"")
			old.apply(without).does("update " + test).quiet()
		}
		generatedNewValues = now
		later := s.with(NewProviderServer)
		if changed {
			later.plan(without).does().quiet()
			continue
		}
		later.plan(without).does("update "+test).warns(test, "goes on").changes(test, planned{"disabled": {true, false}})
		later.plan(testFirewallRule("test", "disabled = true")).does().quiet()
	}
}

// What is replaced without the line comes back on, also when somebody has turned it off by hand.
func TestItemReplacedGoesOn(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	s := newTestSwitched(t, "/interface/xfrm")
	const test = "routeros_interface_xfrm.test"
	config := func(mtu int, line string) string {
		return fmt.Sprintf("resource \"routeros_interface_xfrm\" \"test\" {\n  name = \"branch\"\n  mtu  = %d\n  %s\n}\n", mtu, line)
	}
	item := MikrotikItem{"name": "branch"}
	s.apply(config(1400, "disabled = true")).does("create " + test)
	// RouterOS cannot turn it off again when it went on in place: the plan replaces it.
	s.plan(config(1400, "")).does("replace "+test).warns(test, `The XFRM interface "branch"`, "goes on", "is replaced without a line for disabled")
	s.apply(config(1400, "")).does("delete "+test, "create "+test).about(test).warns(test, "goes on")
	if s.off(item) {
		t.Error("the interface is off")
	}
	s.byHand(item, MikrotikItem{"disabled": "true"})
	s.plan(config(1400, "")).does().quiet()
	s.plan(config(1300, "")).does("replace "+test).warns(test, "goes on")
	s.plan(config(1300, "disabled = true")).does("replace " + test).quiet()
	// The provider does not get to know of -replace or of a tainted resource: without a record it cannot warn.
	s.plan(config(1400, ""), tfexec.Replace(test)).does("replace " + test).quiet()
	s.apply(config(1400, "disabled = true")).does().quiet()
	s.byHand(item, MikrotikItem{"comment": "a"})
	s.apply(config(1400, "disabled = true\n  comment = \"b\"")).does("update " + test)
	s.plan(config(1400, "comment = \"b\""), tfexec.Replace(test)).does("replace "+test).warns(test, "goes on")
	s.taint(test)
	s.apply(config(1400, "comment = \"b\"")).does("delete "+test, "create "+test).omits("goes on")
	if s.off(item) {
		t.Error("the new interface is off")
	}
}

// ignore_changes keeps an item off, but not the new one in its place, and no plan can warn: see switchedWarning. The guide
// says so. If this warns one day, change the guide.
func TestItemReplacedWithoutWarning(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	s := newTestSwitched(t, "/interface/xfrm")
	const test, ignored = "routeros_interface_xfrm.test", "lifecycle {\n    ignore_changes = [disabled]\n  }"
	config := func(mtu int, lines string) string {
		return fmt.Sprintf("resource \"routeros_interface_xfrm\" \"test\" {\n  name = \"branch\"\n  mtu  = %d\n  %s\n}\n", mtu, lines)
	}
	item := MikrotikItem{"name": "branch"}
	s.apply(config(1400, "disabled = true")).does("create " + test)
	s.plan(config(1400, ignored)).does().quiet()
	s.apply(config(1400, "comment = \"a\"\n  "+ignored)).does("update " + test).quiet()
	if !s.off(item) {
		t.Error("the interface is on")
	}
	s.apply(config(1300, "disabled = true\n  "+ignored)).does("delete "+test, "create "+test).quiet()
	if !s.off(item) {
		t.Error("the new interface is on, with the line next to ignore_changes")
	}
	s.apply(config(1350, ignored)).does("delete "+test, "create "+test).quiet()
	if s.off(item) {
		t.Error("the new interface is off")
	}
}

// The apply does not know the item that it replaces, so the plan warns about a value that is not known yet.
func TestItemReplacedForUnknown(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const it = "terraform_data.it"
	late := func(v, config string) string {
		return fmt.Sprintf("resource \"terraform_data\" \"it\" {\n  input = %q\n}\n", v) + config
	}
	s, item := newTestSwitched(t, "/interface/xfrm"), MikrotikItem{"name": "branch"}
	const test = "routeros_interface_xfrm.test"
	config := func(v string, mtu int) string {
		return late(v, fmt.Sprintf("resource \"routeros_interface_xfrm\" \"test\" {\n  name     = \"branch\"\n  mtu      = %d\n"+
			"  disabled = terraform_data.it.output == \"off\" ? true : null\n}\n", mtu))
	}
	s.apply(config("off", 1400)).does("create "+it, "create "+test)
	s.plan(config("off", 1300)).does("replace " + test).quiet() // Known, and the line is there.
	s.apply(config("on", 1300)).does("update "+it, "delete "+test, "create "+test).
		warns(test, `The XFRM interface "branch"`, "can go on", "is replaced, and disabled is known only in the apply", "disabled = true")
	if s.off(item) {
		t.Error("the new interface is off")
	}
	s.plan(config("off", 1400)).does("update "+it, "replace "+test).quiet() // It is on already.
}

// Where a new item is off, a value that is not known yet can turn it off.
func TestItemReplacedCanGoOff(t *testing.T) {
	r := switchedTestResource(t, "routeros_interface_pppoe_client")
	before := nullAttributes(r.stateType)
	before["id"], before[KeyName], before[KeyDisabled] = cty.StringVal("*1"), cty.StringVal("wan"), cty.False
	config := nullAttributes(r.stateType)
	config[KeyDisabled] = cty.UnknownVal(cty.Bool)
	got := r.switchedWarning("routeros_interface_pppoe_client", "", cty.ObjectVal(before), cty.ObjectVal(config), cty.ObjectVal(config), true)
	if len(got) != 1 || !strings.HasPrefix(got[0].Summary, `The PPPoE client "wan" (*1) can go off`) || !strings.Contains(got[0].Detail, "disabled = false") ||
		!strings.Contains(got[0].Detail, lineLost) {
		t.Errorf("%+v", got)
	}
	if got := r.switchedWarning("routeros_interface_pppoe_client", "", cty.ObjectVal(before), cty.ObjectVal(config), cty.ObjectVal(config), false); got != nil {
		t.Errorf("not replaced, so the apply warns: %+v", got)
	}
}

// A new app is off, so it is a removed disabled = false that changes something.
func TestItemGoesOff(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	const test = "routeros_app.test"
	a.apply(a.config("a", "disabled = false\n")).does("create " + test)
	a.plan(a.config("a", "")).does("update "+test).warns(test, "The app ", "goes off: disabled was removed from this routeros_app", "disabled = false").
		includes(test, planned{"disabled": {false, true}})
	a.apply(a.config("a", "disabled = true\n")).does("update " + test)
	a.plan(a.config("a", "")).does().quiet()
}

// A client whose line was removed while 2.24 was in use goes off in the first plan after the update, and the plan says what
// can be lost with it.
func TestItemGoesOffAfterUpdate(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test = "routeros_interface_pppoe_client.test"
	s := newTestSwitched(t, "/interface/pppoe-client")
	config := func(line string) string {
		return "resource \"routeros_interface_pppoe_client\" \"test\" {\n  name = \"internet\"\n  interface = [\"ether1\"]\n  user = \"a\"\n  " + line + "\n}\n"
	}
	now := generatedNewValues
	defer func() { generatedNewValues = now }()
	generatedNewValues = map[string]map[string][]string{}
	old := s.with(NewProviderServer)
	old.apply(config("disabled = false")).does("create " + test)
	old.apply(config("")).does().quiet()
	generatedNewValues = now
	later := s.with(NewProviderServer)
	later.plan(config("")).does("update "+test).changes(test, planned{"disabled": {false, true}}).warns(test, `The PPPoE client "internet" (`, " of "+s.host+" goes off",
		"The router can lose its connection to the internet with it, or the one that Terraform itself uses.", "disabled = false", "Use Safe Mode for this apply", "api:// or apis://")
	later.plan(config("disabled = false")).does().quiet()
	later.apply(config("")).does("update " + test)
	if !s.off(MikrotikItem{"name": "internet"}) {
		t.Error("the client is on")
	}
	later.plan(config("")).does().quiet()
}

// What RouterOS made itself never was a new item.
func TestItemOfRouterStays(t *testing.T) {
	r := switchedTestResource(t, "routeros_ip_hotspot_user")
	private, err := withHidden(nil, map[string]*bool{KeyDisabled: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	state := func(more map[string]cty.Value) cty.Value {
		v := nullAttributes(r.stateType)
		v[KeyDisabled] = cty.True
		maps.Copy(v, more)
		return cty.ObjectVal(v)
	}
	config := cty.ObjectVal(nullAttributes(r.stateType))
	for name, tt := range map[string]struct {
		state map[string]cty.Value
		goes  bool
	}{
		"of somebody":       {nil, true},
		"no default":        {map[string]cty.Value{"default": cty.False, "dynamic": cty.False}, true},
		"a default entry":   {map[string]cty.Value{"default": cty.True}, false},
		"a dynamic entry":   {map[string]cty.Value{"dynamic": cty.True}, false},
		"not known by name": {map[string]cty.Value{"name": cty.StringVal("default")}, true},
	} {
		if _, goes := r.reset(private, state(tt.state), config)[KeyDisabled]; goes != tt.goes {
			t.Errorf("%s: goes on: %v, want %v", name, goes, tt.goes)
		}
	}
	mpls := switchedTestResource(t, "routeros_mpls_interface")
	entry := nullAttributes(mpls.stateType)
	entry[KeyDisabled], entry["builtin"] = cty.True, cty.True
	if _, goes := mpls.reset(private, cty.ObjectVal(entry), cty.ObjectVal(nullAttributes(mpls.stateType)))[KeyDisabled]; goes {
		t.Error("the entry of MPLS that RouterOS has from the start goes on")
	}
	wifi := switchedTestResource(t, "routeros_interface_wireless")
	if !slices.Contains(wifi.routerMade(), "default_name") {
		t.Error("an interface of the hardware looks like a new one")
	}
}

func switchedTestResource(t *testing.T, name string) leftOutResource {
	t.Helper()
	r, ok := providerServer(Provider()).(*leftOutServer).resources[name]
	if !ok {
		t.Fatalf("no resource %s", name)
	}
	return r
}

// The warning says what a rule lets through only for one that does.
func TestSwitchedEffect(t *testing.T) {
	r := switchedTestResource(t, "routeros_ip_firewall_filter")
	with := func(action cty.Value) cty.Value {
		v := nullAttributes(r.stateType)
		v["action"] = action
		return cty.ObjectVal(v)
	}
	item, none := switchedItems["/ip/firewall/filter"], with(cty.NullVal(cty.String))
	for _, tt := range []struct {
		prior, planned cty.Value
		want           string
	}{
		{none, with(cty.StringVal("accept")), item.accepts},
		{none, with(cty.StringVal("fasttrack-connection")), item.accepts},
		{none, with(cty.StringVal("drop")), item.opens},
		{with(cty.StringVal("drop")), with(cty.UnknownVal(cty.String)), item.opens},
		{none, none, item.accepts},
	} {
		if got := item.effect(tt.prior, tt.planned); got != tt.want {
			t.Errorf("%#v: %q, want %q", tt.planned.GetAttr("action"), got, tt.want)
		}
	}
}

// opensNothing are the menus with a secret or with rules for traffic where the warning says only that the item goes on.
var opensNothing = map[string]string{
	"/container/envs":                  "a value for a container",
	"/interface/vrrp":                  "an address that several routers share",
	"/ip/dhcp-server/lease":            "the address of one device",
	"/ip/proxy/cache":                  "what the web proxy keeps",
	"/ip/proxy/direct":                 "how the web proxy goes on",
	"/mpls/ldp":                        "labels for routes",
	"/mpls/ldp/neighbor":               "labels for routes",
	"/routing/ospf/interface":          "RouterOS 6",
	"/routing/ospf/interface-template": "routes, as the rest of the protocol",
	"/routing/rip/interface-template":  "routes, as the rest of the protocol",
	"/routing/rip/keys":                "a key of a protocol that runs anyway",
	"/system/keymat-provider":          "keys for interfaces that are on anyway",
}

// Where an item has a secret, or is of the firewall or an account, the warning says what it means that it goes on.
func TestSwitchedItems(t *testing.T) {
	found := map[string]bool{}
	for name, r := range providerServer(Provider()).(*leftOutServer).resources {
		path := r.path()
		value, ok := r.resets[KeyDisabled]
		if !ok {
			continue // It never goes on or off for a removed line, so nothing shows a text about it.
		}
		found[path] = true
		if value.True() && switchedItems[path].closes == "" {
			t.Errorf("%s (%s): say in switchedItems what ends when one goes off", name, path)
		}
		needs := strings.Contains(path, "/firewall/") || strings.Contains(path, "/access")
		for _, attr := range r.schema {
			needs = needs || attr.Sensitive
		}
		_, has := switchedItems[path]
		if _, not := opensNothing[path]; needs && !has && !not || has && not {
			t.Errorf("%s (%s): say in switchedItems what it means that one goes on, or in opensNothing why it means nothing more", name, path)
		}
	}
	for _, all := range [][]string{slices.Collect(maps.Keys(switchedItems)), slices.Collect(maps.Keys(opensNothing))} {
		for _, path := range all {
			if !found[path] {
				t.Errorf("%s: no removed line turns an item on or off there", path)
			}
		}
	}
	for path, item := range switchedItems {
		if item.what == "" || (item.opens == "") == (item.closes == "") {
			t.Errorf("%s: %+v", path, item)
		}
	}
}

// The warning has no secret: a name can be one.
func TestSwitchedWarningHides(t *testing.T) {
	r := switchedTestResource(t, "routeros_snmp_community")
	before := nullAttributes(r.stateType)
	before["id"], before[KeyName], before[KeyDisabled] = cty.StringVal("*1"), cty.StringVal("a-secret"), cty.True
	after := maps.Clone(before)
	after[KeyDisabled] = cty.False
	got := r.switchedWarning("routeros_snmp_community", "192.0.2.1", cty.ObjectVal(before), cty.ObjectVal(nullAttributes(r.stateType)), cty.ObjectVal(after), false)
	if len(got) != 1 || got[0].Severity != tfprotov5.DiagnosticSeverityWarning || !strings.HasPrefix(got[0].Summary, "The SNMP community (*1) of 192.0.2.1 goes on") ||
		strings.Contains(got[0].Summary+got[0].Detail, "a-secret") {
		t.Errorf("%+v", got)
	}
}

// The guide names the resources whose items go off, and those whose items stay as they are. All others go on.
func TestSwitchedInGuide(t *testing.T) {
	guide, err := os.ReadFile("../templates/guides/removing_a_line.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(guide), "### Items that go off")
	off, rest, _ := strings.Cut(rest, "### Items that stay as they are")
	stay, _, ok := strings.Cut(rest, "### More about these items")
	if !ok {
		t.Fatal("no lists in the guide")
	}
	names := func(text string) (names []string) {
		for _, m := range regexp.MustCompile("`(routeros_[a-z0-9_]+)`").FindAllStringSubmatch(text, -1) {
			names = append(names, m[1])
		}
		slices.Sort(names)
		return names
	}
	var goesOff, stays []string
	on := 0
	for name, r := range providerServer(Provider()).(*leftOutServer).resources {
		if attr := r.schema[KeyDisabled]; attr == nil || !attr.Optional || !slices.Contains(r.hidden, KeyDisabled) {
			continue
		}
		switch value, ok := r.resets[KeyDisabled]; {
		case !ok:
			stays = append(stays, name)
		case value.True():
			goesOff = append(goesOff, name)
		default:
			on++
		}
	}
	slices.Sort(goesOff)
	slices.Sort(stays)
	if got := names(off); !slices.Equal(got, goesOff) {
		t.Errorf("the guide says that these go off: %q, want %q", got, goesOff)
	}
	if got := names(stay); !slices.Equal(got, stays) {
		t.Errorf("the guide says that these stay: %q, want %q", got, stays)
	}
	if on < 150 {
		t.Errorf("only %d resources turn an item on", on)
	}
}
