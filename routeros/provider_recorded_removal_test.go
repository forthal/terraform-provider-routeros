package routeros

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The rules with a log whose removal the provider hides, and the start of one.
var rulesWithHiddenLog = map[string]string{
	"routeros_interface_bridge_filter": "chain = \"forward\"\n  action = \"accept\"",
	"routeros_ip_firewall_filter":      "chain = \"forward\"\n  action = \"accept\"",
	"routeros_ip_firewall_nat":         "chain = \"srcnat\"\n  action = \"accept\"",
	"routeros_ip_firewall_raw":         "chain = \"prerouting\"\n  action = \"accept\"",
	"routeros_ipv6_firewall_nat":       "chain = \"srcnat\"\n  action = \"accept\"",
}

// A log that was in the configuration is turned off when it is removed, and one
// that was never there stays as it is on the router.
func TestRemovedLog(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(rulesWithHiddenLog)) {
		t.Run(name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{})
			path := testAccProvider.ResourcesMap[name].Schema[MetaResourcePath].Default.(string)
			rule := func(args ...string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n  %s\n}\n", name, rulesWithHiddenLog[name], strings.Join(args, "\n  "))
			}
			const on, off, note, other = "log = true", "log = false", `comment = "a"`, `comment = "b"`
			tf, test := newTerraformCLI(t), name+".test"
			onRouter := func(want string) {
				t.Helper()
				f.mu.Lock()
				defer f.mu.Unlock()
				if got := f.menus[path][0]["log"]; got != want {
					t.Errorf("log on the router is %q, want %q", got, want)
				}
			}
			byHand := func(v string) {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.menus[path][0]["log"] = v
			}
			goesOff, otherNote, sameNote := planned{"log": {true, false}}, planned{"comment": {"a", "b"}}, planned{"comment": {"b", "a"}}
			create, update := "create "+test, "update "+test
			plan := func(config string, want planned) {
				t.Helper()
				if r := tf.plan(config).quiet(); want == nil {
					r.does()
				} else {
					r.does(update).changes(test, want)
				}
			}

			// Removed, and then turned on by hand.
			tf.apply(rule(on, note)).does(create)
			onRouter("yes")
			plan(rule(on, note), nil)
			plan(rule(note), goesOff)
			tf.apply(rule(note)).does(update)
			onRouter("no")
			plan(rule(note), nil)
			byHand("yes")
			plan(rule(note), nil)
			tf.updates(rule(other), test, otherNote)
			onRouter("yes")

			// Removed, together with another change.
			tf.apply(rule(off, other)).does(update)
			onRouter("no")
			tf.apply(rule(on, other)).does(update)
			tf.updates(rule(note), test, planned{"comment": {"b", "a"}, "log": {true, false}})
			onRouter("no")

			// Turned off by hand before.
			tf.apply(rule(on, note)).does(update)
			byHand("no")
			plan(rule(note), nil)
			tf.updates(rule(other), test, otherNote)
			byHand("yes")
			plan(rule(other), nil)

			// ignore_changes is for what others set, also after it is gone.
			const ignore = "lifecycle { ignore_changes = [log] }"
			tf.updates(rule(note, ignore), test, sameNote)
			plan(rule(note), nil)

			// The router refuses the change: the next plan has it again.
			tf.apply(rule(off, note)).does(update)
			tf.apply(rule(on, note)).does(update)
			f.mu.Lock()
			f.refuses["log=no"] = "not now"
			f.mu.Unlock()
			tf.applyFails(rule(note)).refuses(test, "not now")
			onRouter("yes")
			f.mu.Lock()
			delete(f.refuses, "log=no")
			f.mu.Unlock()
			plan(rule(note), goesOff)
			tf.apply(rule(note)).does(update)
			onRouter("no")

			// Only a true that is on the router is a record. After a false, or after somebody
			// turned it off, what is turned on by hand stays on.
			tf.apply(rule(off, note)).does()
			byHand("yes")
			plan(rule(note), nil)
			byHand("no")
			tf.apply(rule(on, note)).does(update)
			byHand("no")
			tf.apply(rule(note)).does() // It writes the state of the refresh.
			byHand("yes")
			plan(rule(note), nil)

			// A rule whose log the router has never reported: the state has null.
			tf.destroy(rule(note))
			f.mu.Lock()
			f.hides = map[string]string{"log": "no"}
			f.mu.Unlock()
			tf.apply(rule(other)).does(create)
			if has := tf.resource(test).AttributeValues; has["comment"] != "b" || has["log"] != nil {
				t.Errorf("the state has %v", has)
			}
			plan(rule(other), nil)
			byHand("yes")
			plan(rule(other), nil)
			byHand("no")
			tf.updates(rule(on, other), test, planned{"log": {nil, true}})
			plan(rule(other), goesOff)
			tf.apply(rule(other)).does(update)
			onRouter("no")
			plan(rule(other), nil)
			f.mu.Lock()
			f.hides = nil
			f.mu.Unlock()

			// Nor does an update that the router refuses make a record of what ignore_changes left alone.
			byHand("yes")
			refuse := func(what string) {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.refuses = map[string]string{what: "not now"}
			}
			refuse("comment=a")
			tf.applyFails(rule(note, ignore)).refuses(test, "not now")
			refuse("")
			plan(rule(other), nil)
			tf.apply(rule(other)).does()
			onRouter("yes")

			// Nor one that did not turn it on.
			byHand("no")
			refuse("log=yes")
			tf.applyFails(rule(on, other)).refuses(test, "not now")
			refuse("")
			plan(rule(other), nil)
			tf.apply(rule(other)).does()
			byHand("yes")
			plan(rule(other), nil)

			// But one that failed for another reason keeps the record.
			tf.apply(rule(off, note)).does(update)
			tf.apply(rule(on, note)).does(update)
			refuse("comment=b")
			tf.applyFails(rule(on, other)).refuses(test, "not now")
			refuse("")
			plan(rule(note), goesOff)
			tf.apply(rule(note)).does(update)
			onRouter("no")

			// So does one that should have turned it off, and the line goes after that.
			tf.apply(rule(on, note)).does(update)
			refuse("log=no")
			tf.applyFails(rule(off, note)).refuses(test, "not now")
			refuse("")
			onRouter("yes")
			plan(rule(note), goesOff)
			tf.apply(rule(note)).does(update)
			onRouter("no")

			// But a log that was turned on by hand gets no record from it.
			byHand("yes")
			refuse("log=no")
			tf.applyFails(rule(off, note)).refuses(test, "not now")
			refuse("")
			plan(rule(note), nil)
			byHand("no")

			// A state of a release before this: nothing until a change was applied.
			tf.apply(rule(note)).does()
			tf.destroy(rule(note))
			tf.with(released).apply(rule(on, note))
			plan(rule(note), nil)
			tf.apply(rule(on, other)).does(update)
			plan(rule(other), goesOff)

			// Nor is an import a record.
			id := f.menus[path][0][".id"]
			tf.stateRm(test)
			tf.imports(rule(other), test, id)
			plan(rule(other), nil)
			onRouter("yes")
		})
	}
}

// Every attribute whose removal a plan hides is recorded when it was in the
// configuration. What nobody has measured shows nothing after that, as in this test.
func TestConfiguredHidden(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	const path, test = "/interface/bridge", "routeros_interface_bridge.test"
	bridge := func(args ...string) string {
		return "resource \"routeros_interface_bridge\" \"test\" {\n  name = \"lan\"\n  " + strings.Join(args, "\n  ") + "\n}\n"
	}
	tf := newTerraformCLI(t)
	const create, update = "create " + test, "update " + test
	// private changes the private data in the state, and returns what hiddenKey has.
	private := func(change func(map[string]any)) string {
		t.Helper()
		file := tf.stateFile()
		b, err := os.ReadFile(file)
		var state map[string]any
		if err != nil || json.Unmarshal(b, &state) != nil {
			t.Fatal("no state", err)
		}
		instance := state["resources"].([]any)[0].(map[string]any)["instances"].([]any)[0].(map[string]any)
		var data []byte // In base64, as encoding/json has it.
		if text, _ := json.Marshal(instance["private"]); json.Unmarshal(text, &data) != nil {
			t.Fatalf("private: %s", text)
		}
		m, err := privateData(data)
		if err != nil {
			t.Fatal(err)
		}
		if change != nil {
			change(m)
			instance["private"], _ = json.Marshal(m)
			b, _ = json.Marshal(state)
			if err := os.WriteFile(file, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		text, _ := json.Marshal(m[hiddenKey])
		return string(text)
	}
	recorded := func(want string) {
		t.Helper()
		if got := private(nil); got != want {
			t.Errorf("recorded %s, want %s", got, want)
		}
	}
	router := func(change func(item MikrotikItem)) {
		f.mu.Lock()
		defer f.mu.Unlock()
		change(f.menus[path][0])
	}
	refuse := func(refused map[string]string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.refuses = refused
	}

	tf.apply(bridge("mtu = 1400", "mvrp = true", "disabled = false", "comment = \"a\"")).does(create)
	const all = `{"disabled":false,"mtu":null,"mvrp":true}`
	recorded(all)

	// A removed line of what nobody has measured shows nothing, and what is left is recorded with the next change.
	tf.plan(bridge("comment = \"a\"")).does().quiet()
	tf.apply(bridge("comment = \"a\"")).does()
	recorded(all)
	router(func(item MikrotikItem) {
		if item["mtu"] != "1400" || item["mvrp"] != "yes" {
			t.Errorf("a removed line changed the router: %v", item)
		}
	})
	tf.updates(bridge("mtu = 1400", "comment = \"b\""), test, planned{"comment": {"a", "b"}}).quiet()
	recorded(`{"mtu":null}`)

	// What only ignore_changes puts into the plan was not configured.
	tf.apply(bridge("mvrp = true", "comment = \"c\"", "lifecycle { ignore_changes = [mtu] }")).does(update)
	recorded(`{"mvrp":true}`)

	// Nor was a value written that the configuration has next to ignore_changes. A record from before stays, and
	// what the router has in another form is recorded.
	const ignoreMtu = "lifecycle { ignore_changes = [mtu] }"
	tf.apply(bridge("mtu = 9000", "mvrp = true", "comment = \"c2\"", ignoreMtu)).does(update)
	recorded(`{"mvrp":true}`)
	tf.apply(bridge("mtu = 1400", "mvrp = true", "comment = \"c3\"", ignoreMtu)).does(update)
	recorded(`{"mtu":null,"mvrp":true}`)
	tf.apply(bridge("mtu = 9000", "mvrp = true", "comment = \"c4\"", ignoreMtu)).does(update)
	recorded(`{"mtu":null,"mvrp":true}`)
	tf.apply(bridge("ageing_time = \"5m\"", "comment = \"c5\"")).does(update)
	router(func(item MikrotikItem) { item["ageing-time"] = "00:05:00" })
	private(func(m map[string]any) { delete(m, hiddenKey) })
	tf.updates(bridge("ageing_time = \"300s\"", "comment = \"c6\""), test, planned{"comment": {"c5", "c6"}})
	recorded(`{"ageing_time":null}`)
	private(func(m map[string]any) {
		if m[normalisedKey] != nil {
			t.Errorf("%s is in the state: %v", normalisedKey, m)
		}
	})

	// Switched by hand: the bool is not of the configuration any more. A number that somebody has changed still is.
	tf.apply(bridge("mtu = 1500", "mvrp = true", "comment = \"c\"")).does(update)
	router(func(item MikrotikItem) { item["mtu"], item["mvrp"] = "1300", "no" })
	tf.refresh(bridge("comment = \"c\""))
	recorded(`{"mtu":null}`)

	// What the router refuses is not recorded, and what was there before stays.
	tf.apply(bridge("mvrp = true", "comment = \"d\"")).does(update)
	refuse(map[string]string{"mtu=1200": "not now"})
	tf.applyFails(bridge("mtu = 1200", "comment = \"e\"")).refuses(test, "not now")
	refuse(nil)
	recorded(`{"mvrp":true}`)

	// What this release does not hide leaves the record with a refresh.
	private(func(m map[string]any) { m[hiddenKey].(map[string]any)["no_such_attribute"] = nil })
	tf.refresh(bridge("mvrp = true", "comment = \"d\""))
	recorded(`{"mvrp":true}`)

	// A log of 2.21 to 2.23 is taken over. Nothing is recorded for a state of a release before that, or of an import.
	private(func(m map[string]any) { delete(m, hiddenKey); m[switchesKey] = []string{"mvrp"} })
	tf.refresh(bridge("comment = \"d\""))
	if got := private(func(m map[string]any) {
		if m[switchesKey] != nil {
			t.Errorf("the old key is still there: %v", m)
		}
		delete(m, hiddenKey)
	}); got != "null" {
		t.Errorf("not deleted: %s", got)
	}
	tf.plan(bridge("mvrp = true", "comment = \"d\""))
	recorded("null")
	id := ""
	router(func(item MikrotikItem) { id = item[".id"] })
	tf.stateRm(test)
	tf.imports(bridge("mvrp = true"), test, id)
	recorded("null")
}

// What an apply records, after an error too.
func TestHiddenConfigured(t *testing.T) {
	r := leftOutResource{schema: map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/a")}, hidden: []string{"mtu", "on"}}
	object := func(mtu, on cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{"mtu": mtu, "on": on})
	}
	noMtu, noOn := cty.NullVal(cty.Number), cty.NullVal(cty.Bool)
	mtu := cty.NumberIntVal(1400)
	for name, tt := range map[string]struct {
		config, now cty.Value
		private     string
		failed      bool
		want        string
	}{
		"nothing":                       {object(noMtu, noOn), object(mtu, cty.True), `{"mtu":null,"on":true}`, false, `{}`},
		"both":                          {object(mtu, cty.True), object(mtu, cty.True), ``, false, `{"mtu":null,"on":true}`},
		"a false":                       {object(noMtu, cty.False), object(noMtu, cty.False), ``, false, `{"on":false}`},
		"a false that is not reported":  {object(noMtu, cty.False), object(noMtu, noOn), ``, false, `{"on":false}`},
		"a true that it did not take":   {object(noMtu, cty.True), object(noMtu, cty.False), ``, false, `{}`},
		"refused":                       {object(mtu, cty.True), object(mtu, cty.False), ``, true, `{}`},
		"refused, removed":              {object(noMtu, noOn), object(mtu, cty.True), `{"mtu":null,"on":true}`, true, `{"mtu":null,"on":true}`},
		"refused, maybe turned on":      {object(noMtu, cty.True), object(noMtu, cty.True), `{"on":false}`, true, `{"on":true}`},
		"refused, maybe not turned off": {object(noMtu, cty.False), object(noMtu, cty.False), `{"on":true}`, true, `{"on":true}`},
	} {
		if tt.private == "" {
			tt.private = "{}"
		}
		private := []byte(`{"` + hiddenKey + `":` + tt.private + `}`)
		if got, _ := json.Marshal(r.hiddenConfigured(tt.config, tt.config, tt.now, private, tt.failed)); string(got) != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
	// The plan has another value than the configuration.
	config, planned := object(mtu, noOn), object(cty.NumberIntVal(1500), noOn)
	for private, want := range map[string]string{
		`{}`:                                 `{}`,
		`{"normalised":["mtu"]}`:             `{"mtu":null}`,
		`{"normalised":["mtu2"]}`:            `{}`,
		`{"configured_hidden":{"mtu":null}}`: `{"mtu":null}`,
	} {
		if got, _ := json.Marshal(r.hiddenConfigured(config, planned, planned, []byte(private), false)); string(got) != want {
			t.Errorf("%s: %s, want %s", private, got, want)
		}
	}
}

// An attribute that another release showed, or hid, keeps its record.
func TestCarriedRecord(t *testing.T) {
	state := cty.ObjectVal(map[string]cty.Value{"mtu": cty.NumberIntVal(1400), "on": cty.True, "off": cty.NullVal(cty.Bool), "note": cty.StringVal("a")})
	for name, tt := range map[string]struct {
		names, hidden []string
		private, want string
	}{
		"nothing moves":   {[]string{"note"}, []string{"mtu", "off", "on"}, `{"configured":["note"],"configured_hidden":{"mtu":null}}`, `{"configured":["note"],"configured_hidden":{"mtu":null}}`},
		"now shown":       {[]string{"mtu", "note", "on"}, []string{"off"}, `{"configured":["note"],"configured_hidden":{"mtu":null,"off":false,"on":true}}`, `{"configured":["mtu","note","on"],"configured_hidden":{"off":false}}`},
		"now hidden":      {[]string{"note"}, []string{"mtu", "off", "on"}, `{"configured":["mtu","note","off","on"]}`, `{"configured":["note"],"configured_hidden":{"mtu":null,"off":false,"on":true}}`},
		"of 2.23":         {[]string{"note", "on"}, []string{"mtu", "off"}, `{"configured":["note"],"configured_switches":["on"]}`, `{"configured":["note","on"]}`},
		"no record":       {[]string{"mtu", "note"}, []string{"off", "on"}, `{"configured_hidden":{"mtu":null}}`, `{"configured_hidden":{"mtu":null}}`},
		"another key":     {[]string{"mtu"}, nil, `{"configured":[],"configured_hidden":{"mtu":null},"schema_version":"1"}`, `{"configured":["mtu"],"schema_version":"1"}`},
		"gone altogether": {[]string{"note"}, nil, `{"configured":["note"],"configured_hidden":{"gone":null}}`, `{"configured":["note"],"configured_hidden":{"gone":null}}`},
	} {
		r := leftOutResource{stateType: state.Type(), names: tt.names, hidden: tt.hidden}
		got, err := r.carried([]byte(tt.private), state)
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: %s %v, want %s", name, got, err, tt.want)
		}
	}
}

// The same through the server, with a bridge that shows the removal of its arp, which the release before hid:
// a plan has the record of the line, with a refresh and without one.
func TestCarriedRecordServer(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	const bridge = "routeros_interface_bridge"
	shows := func() tfprotov5.ProviderServer {
		p := Provider()
		s := maps.Clone(p.ResourcesMap[bridge].Schema)
		arp := *s["arp"]
		arp.DiffSuppressFunc, arp.Computed = nil, false
		s["arp"] = &arp
		r := *p.ResourcesMap[bridge]
		r.Schema = s
		p.ResourcesMap[bridge] = &r
		return providerServer(p)
	}
	config := func(args string) string {
		return fmt.Sprintf("resource %q \"test\" {\n  name = \"lan\"\n  %s\n}\n", bridge, args)
	}
	const test = bridge + ".test"
	for _, refresh := range []bool{true, false} {
		tf := newTerraformCLI(t)
		tf.apply(config("arp = \"disabled\"")).does("create " + test)
		later := tf.with(shows)
		later.plan(config("arp = \"disabled\""), tfexec.Refresh(refresh)).does()
		// Nobody has measured how to clear it. For a state without a record, that is no error, and the line would just go.
		later.planFails(config(""), tfexec.Refresh(refresh)).refuses(test, "arp cannot be removed from the configuration")
		// The state goes on to be a record: what somebody else sets does not come into it.
		f.mu.Lock()
		f.menus["/interface/bridge"][0]["comment"] = "by hand"
		f.mu.Unlock()
		later.refresh(config("arp = \"disabled\""))
		if has := later.resource(test).AttributeValues; has["arp"] != "disabled" || has["comment"] == "by hand" {
			t.Errorf("the state has %v", has)
		}
		later.destroy(config("arp = \"disabled\""))
	}
}

// Each attribute that a user can remove is in one of the groups, so that none is forgotten.
func TestRemovalGroups(t *testing.T) {
	hidden, defaults := 0, 0
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		shown, kept := shownWhenLeftOut(r.Schema), hiddenWhenLeftOut(r.Schema)
		hidden += len(kept)
		for _, attr := range kept {
			if onlyInProvider(r.Schema, attr) {
				t.Errorf("%s: %s is not on the router, and is recorded", name, attr)
			}
			if r.Schema[attr].Default != nil {
				defaults++
			}
		}
		for _, group := range [][]string{shown, alwaysManaged[path]} {
			for _, attr := range group {
				if slices.Contains(kept, attr) {
					t.Errorf("%s: the removal of %s is shown and hidden", name, attr)
				}
			}
		}
		for _, attr := range switches(r.Schema) {
			if !slices.Contains(kept, attr) {
				t.Errorf("%s: nothing records %s, which its removal turns off", name, attr)
			}
		}
		for attr, a := range r.Schema {
			_, block := a.Elem.(*schema.Resource)
			if !a.Optional || block || a.Default != nil && !keptWhenLeftOut(r.Schema, attr) || reMetadataFields.MatchString(attr) || onlyInProvider(r.Schema, attr) {
				continue
			}
			if !slices.Contains(shown, attr) && !slices.Contains(kept, attr) && !slices.Contains(alwaysManaged[path], attr) {
				t.Errorf("%s: a plan does not show the removal of %s, and nothing records it", name, attr)
			}
			if slices.Contains(kept, attr) && !slices.Contains(shown, attr) {
				if s := providerServer(&schema.Provider{ResourcesMap: map[string]*schema.Resource{name: r}}).(*leftOutServer); !slices.Contains(s.resources[name].hidden, attr) {
					t.Errorf("%s: the server does not record %s", name, attr)
				}
			}
		}
	}
	if defaults < 20 {
		t.Errorf("only %d attributes with a default and a hidden removal", defaults)
	}
	if hidden < 1000 {
		t.Errorf("only %d attributes with a hidden removal", hidden)
	}
}

// With safe_mode, the state is as before an update that failed: what it did not turn
// on is no record, also when nobody refreshed the state since.
func TestRemovedLogSafeMode(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	testFakeRouter(t, &lifecycleRun{}) // Clears the environment.
	r := newSafeModeRouter(t)
	t.Setenv("ROS_HOSTURL", "api://"+r.address)
	t.Setenv("ROS_SAFE_MODE", "true")
	refuse := false
	r.answer = func(_, command string) string {
		if refuse && command == safeModeFilter+"/set" {
			return "not now"
		}
		return ""
	}
	set := func(refused bool, log string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		refuse = refused
		for _, item := range r.items {
			if item["path"] == safeModeFilter && log != "" {
				item["log"] = log
			}
		}
	}
	rule := func(args string) string {
		return fmt.Sprintf("resource \"routeros_ip_firewall_filter\" \"test\" {\n  %s\n  %s\n}\n", rulesWithHiddenLog["routeros_ip_firewall_filter"], args)
	}
	tf := newTerraformCLI(t)
	const test = "routeros_ip_firewall_filter.test"
	goesOff := func(config string) {
		t.Helper()
		tf.plan(config).does("update "+test).changes(test, planned{"log": {true, false}})
	}
	tf.apply(rule("log = false")).does("create " + test)
	set(true, "") // This router also warns about a field of its own.
	tf.applyFails(rule("log = true")).errors().refuses(test, "not now")
	set(false, "yes")
	tf.plan(rule("")).does()

	// One that it did not turn off is still a record.
	set(false, "no")
	tf.apply(rule("log = true")).does("update " + test)
	goesOff(rule(""))
	set(true, "")
	tf.applyFails(rule("")).errors().refuses(test, "not now")
	set(false, "")
	goesOff(rule(""))
	tf.apply(rule("")).does("update " + test)
	tf.plan(rule("")).does()

	// A false that it did not write is no record of a log that somebody turned on.
	set(false, "yes")
	set(true, "")
	tf.applyFails(rule("log = false")).errors().refuses(test, "not now")
	set(false, "")
	tf.plan(rule("")).does()

	// It leaves the record of a true from before as it is.
	tf.apply(rule("log = true\n  comment = \"a\"")).does("update " + test)
	set(true, "")
	tf.applyFails(rule("log = false\n  comment = \"a\"")).errors().refuses(test, "not now")
	set(false, "")
	goesOff(rule("comment = \"a\""))
}

// The same on a router: it takes the no, and reports it or nothing.
func TestAccRemovedLog(t *testing.T) {
	for _, rule := range slices.Sorted(maps.Keys(rulesWithHiddenLog)) {
		for _, name := range testNames {
			t.Run(rule+"/"+name, func(t *testing.T) {
				path := testAccProvider.ResourcesMap[rule].Schema[MetaResourcePath].Default.(string)
				config := func(args string) string {
					// Disabled: it matches everything.
					return fmt.Sprintf("%s\nresource %q \"test\" {\n  %s\n  comment = \"t058\"\n  disabled = true\n  %s\n}\n",
						providerConfig, rule, rulesWithHiddenLog[rule], args)
				}
				id := ""
				logs := func(want bool) resource.TestCheckFunc {
					return func(s *terraform.State) error {
						var item MikrotikItem
						if err := testCheckResourceExists(rule+".test", path, &item)(s); err != nil {
							return err
						}
						id = item[Id.String()]
						if got := BoolFromMikrotikJSON(item["log"]); got != want {
							return fmt.Errorf("log on the router is %q, want %v", item["log"], want)
						}
						return nil
					}
				}
				byHand := func(v string) func() {
					return func() {
						c, closeClient, err := testRouterClient()
						if err != nil {
							t.Fatal(err)
						}
						defer closeClient()
						if _, err := UpdateItem(&ItemId{Id, id}, path, MikrotikItem{"log": v}, c); err != nil {
							t.Fatal(err)
						}
					}
				}
				plans := func(checks ...plancheck.PlanCheck) resource.ConfigPlanChecks {
					return resource.ConfigPlanChecks{PreApply: checks}
				}
				empty := plans(plancheck.ExpectEmptyPlan())
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, rule),
					Steps: []resource.TestStep{
						{Config: config("log = true"), Check: logs(true)},
						{Config: config(""), Check: logs(false),
							ConfigPlanChecks: plans(plancheck.ExpectResourceAction(rule+".test", plancheck.ResourceActionUpdate))},
						{Config: config(""), Check: logs(false), ConfigPlanChecks: empty},
						{PreConfig: byHand("yes"), Config: config(""), Check: logs(true), ConfigPlanChecks: empty},
						// A false is no record.
						{Config: config("log = false"), Check: logs(false)},
						{PreConfig: byHand("yes"), Config: config(""), Check: logs(true), ConfigPlanChecks: empty},
						// Nor is a true that somebody turned off.
						{Config: config("log = true\n  log_prefix = \"t058\""), Check: logs(true)},
						{PreConfig: byHand("no"), Config: config("log_prefix = \"t058\""), Check: logs(false), ConfigPlanChecks: empty},
						{PreConfig: byHand("yes"), Config: config("log_prefix = \"t058\""), Check: logs(true), ConfigPlanChecks: empty},
					},
				})
			})
		}
	}
}
