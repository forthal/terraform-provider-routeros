package routeros

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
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
			tf := testTerraform{t, t.TempDir()}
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
			const removal, none = "log = true -> false", "No changes"
			plan := func(config string, want ...string) {
				t.Helper()
				tf.contains(tf.run(NewProviderServer, config, "plan"), append(want, "!Warning")...)
			}
			apply := func(config string, want ...string) {
				t.Helper()
				tf.contains(tf.run(NewProviderServer, config, "apply -auto-approve"), want...)
			}

			// Removed, and then turned on by hand.
			apply(rule(on, note), "1 added")
			onRouter("yes")
			plan(rule(on, note), none)
			plan(rule(note), removal, "1 to change")
			apply(rule(note), "1 changed")
			onRouter("no")
			plan(rule(note), none)
			byHand("yes")
			plan(rule(note), none)
			apply(rule(other), "1 changed", "!log")
			onRouter("yes")

			// Removed, together with another change.
			apply(rule(off, other), "1 changed")
			onRouter("no")
			apply(rule(on, other), "1 changed")
			apply(rule(note), removal, "1 changed")
			onRouter("no")

			// Turned off by hand before.
			apply(rule(on, note), "1 changed")
			byHand("no")
			plan(rule(note), none)
			apply(rule(other), "1 changed", "!log")
			byHand("yes")
			plan(rule(other), none)

			// ignore_changes is for what others set, also after it is gone.
			const ignore = "lifecycle { ignore_changes = [log] }"
			apply(rule(note, ignore), "1 changed", "!log")
			plan(rule(note), none)

			// The router refuses the change: the next plan has it again.
			apply(rule(off, note), "1 changed")
			apply(rule(on, note), "1 changed")
			f.mu.Lock()
			f.refuses["log=no"] = "not now"
			f.mu.Unlock()
			tf.contains(tf.run(NewProviderServer, rule(note), "!apply -auto-approve"), "not now")
			onRouter("yes")
			f.mu.Lock()
			delete(f.refuses, "log=no")
			f.mu.Unlock()
			plan(rule(note), removal)
			apply(rule(note), "1 changed")
			onRouter("no")

			// Only a true that is on the router is a record. After a false, or after somebody
			// turned it off, what is turned on by hand stays on.
			apply(rule(off, note), none)
			byHand("yes")
			plan(rule(note), none)
			byHand("no")
			apply(rule(on, note), "1 changed")
			byHand("no")
			apply(rule(note), none) // It writes the state of the refresh.
			byHand("yes")
			plan(rule(note), none)

			// A rule whose log the router has never reported: the state has null.
			tf.run(NewProviderServer, rule(note), "destroy -auto-approve")
			f.mu.Lock()
			f.hides = map[string]string{"log": "no"}
			f.mu.Unlock()
			apply(rule(other), "1 added")
			tf.contains(tf.run(NewProviderServer, rule(other), "show"), "comment", "!log")
			plan(rule(other), none)
			byHand("yes")
			plan(rule(other), none)
			byHand("no")
			apply(rule(on, other), "+ log = true", "1 changed")
			plan(rule(other), removal)
			apply(rule(other), "1 changed")
			onRouter("no")
			plan(rule(other), none)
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
			tf.contains(tf.run(NewProviderServer, rule(note, ignore), "!apply -auto-approve"), "not now")
			refuse("")
			plan(rule(other), "!log")
			apply(rule(other), "!log = true ->")
			onRouter("yes")

			// Nor one that did not turn it on.
			byHand("no")
			refuse("log=yes")
			tf.contains(tf.run(NewProviderServer, rule(on, other), "!apply -auto-approve"), "not now")
			refuse("")
			apply(rule(other), "!log = true ->")
			byHand("yes")
			plan(rule(other), none)

			// But one that failed for another reason keeps the record.
			apply(rule(off, note), "1 changed")
			apply(rule(on, note), "1 changed")
			refuse("comment=b")
			tf.contains(tf.run(NewProviderServer, rule(on, other), "!apply -auto-approve"), "not now")
			refuse("")
			plan(rule(note), removal)
			apply(rule(note), "1 changed")
			onRouter("no")

			// So does one that should have turned it off, and the line goes after that.
			apply(rule(on, note), "1 changed")
			refuse("log=no")
			tf.contains(tf.run(NewProviderServer, rule(off, note), "!apply -auto-approve"), "not now")
			refuse("")
			onRouter("yes")
			plan(rule(note), removal)
			apply(rule(note), "1 changed")
			onRouter("no")

			// But a log that was turned on by hand gets no record from it.
			byHand("yes")
			refuse("log=no")
			tf.contains(tf.run(NewProviderServer, rule(off, note), "!apply -auto-approve"), "not now")
			refuse("")
			plan(rule(note), none)
			byHand("no")

			// A state of a release before this: nothing until a change was applied.
			apply(rule(note), none)
			tf.run(NewProviderServer, rule(note), "destroy -auto-approve")
			tf.run(released, rule(on, note), "apply -auto-approve")
			plan(rule(note), none)
			apply(rule(on, other), "1 changed")
			plan(rule(other), removal)

			// Nor is an import a record.
			id := f.menus[path][0][".id"]
			tf.run(NewProviderServer, rule(other), "state rm "+name+".test")
			tf.run(NewProviderServer, rule(other), "import "+name+".test "+id)
			plan(rule(other), "!log")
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
	const path, none = "/interface/bridge", "No changes"
	bridge := func(args ...string) string {
		return "resource \"routeros_interface_bridge\" \"test\" {\n  name = \"lan\"\n  " + strings.Join(args, "\n  ") + "\n}\n"
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(config, command string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
	// private changes the private data in the state, and returns what hiddenKey has.
	private := func(change func(map[string]any)) string {
		t.Helper()
		file := filepath.Join(tf.dir, "terraform.tfstate")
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

	run(bridge("mtu = 1400", "mvrp = true", "disabled = false", "comment = \"a\""), "apply -auto-approve", "1 added")
	const all = `{"disabled":false,"mtu":null,"mvrp":true}`
	recorded(all)

	// A removed line of what nobody has measured shows nothing, and what is left is recorded with the next change.
	run(bridge("comment = \"a\""), "plan", none, "!Warning")
	run(bridge("comment = \"a\""), "apply -auto-approve", none)
	recorded(all)
	router(func(item MikrotikItem) {
		if item["mtu"] != "1400" || item["mvrp"] != "yes" {
			t.Errorf("a removed line changed the router: %v", item)
		}
	})
	run(bridge("mtu = 1400", "comment = \"b\""), "apply -auto-approve", "1 changed", "!Warning", "!mvrp = true ->")
	recorded(`{"mtu":null}`)

	// What only ignore_changes puts into the plan was not configured.
	run(bridge("mvrp = true", "comment = \"c\"", "lifecycle { ignore_changes = [mtu] }"), "apply -auto-approve", "1 changed")
	recorded(`{"mvrp":true}`)

	// Nor was a value written that the configuration has next to ignore_changes. A record from before stays, and
	// what the router has in another form is recorded.
	const ignoreMtu = "lifecycle { ignore_changes = [mtu] }"
	run(bridge("mtu = 9000", "mvrp = true", "comment = \"c2\"", ignoreMtu), "apply -auto-approve", "1 changed")
	recorded(`{"mvrp":true}`)
	run(bridge("mtu = 1400", "mvrp = true", "comment = \"c3\"", ignoreMtu), "apply -auto-approve", "1 changed")
	recorded(`{"mtu":null,"mvrp":true}`)
	run(bridge("mtu = 9000", "mvrp = true", "comment = \"c4\"", ignoreMtu), "apply -auto-approve", "1 changed")
	recorded(`{"mtu":null,"mvrp":true}`)
	run(bridge("ageing_time = \"5m\"", "comment = \"c5\""), "apply -auto-approve", "1 changed")
	router(func(item MikrotikItem) { item["ageing-time"] = "00:05:00" })
	private(func(m map[string]any) { delete(m, hiddenKey) })
	run(bridge("ageing_time = \"300s\"", "comment = \"c6\""), "apply -auto-approve", "1 changed", "!ageing_time")
	recorded(`{"ageing_time":null}`)
	private(func(m map[string]any) {
		if m[normalisedKey] != nil {
			t.Errorf("%s is in the state: %v", normalisedKey, m)
		}
	})

	// Switched by hand: the bool is not of the configuration any more. A number that somebody has changed still is.
	run(bridge("mtu = 1500", "mvrp = true", "comment = \"c\""), "apply -auto-approve", "1 changed")
	router(func(item MikrotikItem) { item["mtu"], item["mvrp"] = "1300", "no" })
	run(bridge("comment = \"c\""), "apply -refresh-only -auto-approve")
	recorded(`{"mtu":null}`)

	// What the router refuses is not recorded, and what was there before stays.
	run(bridge("mvrp = true", "comment = \"d\""), "apply -auto-approve", "1 changed")
	refuse(map[string]string{"mtu=1200": "not now"})
	run(bridge("mtu = 1200", "comment = \"e\""), "!apply -auto-approve", "not now")
	refuse(nil)
	recorded(`{"mvrp":true}`)

	// What this release does not hide leaves the record with a refresh.
	private(func(m map[string]any) { m[hiddenKey].(map[string]any)["no_such_attribute"] = nil })
	run(bridge("mvrp = true", "comment = \"d\""), "apply -refresh-only -auto-approve")
	recorded(`{"mvrp":true}`)

	// A log of 2.21 to 2.23 is taken over. Nothing is recorded for a state of a release before that, or of an import.
	private(func(m map[string]any) { delete(m, hiddenKey); m[switchesKey] = []string{"mvrp"} })
	run(bridge("comment = \"d\""), "apply -refresh-only -auto-approve")
	if got := private(func(m map[string]any) {
		if m[switchesKey] != nil {
			t.Errorf("the old key is still there: %v", m)
		}
		delete(m, hiddenKey)
	}); got != "null" {
		t.Errorf("not deleted: %s", got)
	}
	run(bridge("mvrp = true", "comment = \"d\""), "plan")
	recorded("null")
	id := ""
	router(func(item MikrotikItem) { id = item[".id"] })
	run(bridge("mvrp = true"), "state rm routeros_interface_bridge.test")
	run(bridge("mvrp = true"), "import routeros_interface_bridge.test "+id)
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
	for _, command := range []string{"plan", "plan -refresh=false"} {
		tf := testTerraform{t, t.TempDir()}
		tf.contains(tf.run(NewProviderServer, config("arp = \"disabled\""), "apply -auto-approve"), "1 added")
		tf.contains(tf.run(shows, config("arp = \"disabled\""), command), "No changes")
		// Nobody has measured how to clear it. For a state without a record, that is no error, and the line would just go.
		tf.contains(tf.run(shows, config(""), "!"+command), "arp cannot be removed from the configuration")
		// The state goes on to be a record: what somebody else sets does not come into it.
		f.mu.Lock()
		f.menus["/interface/bridge"][0]["comment"] = "by hand"
		f.mu.Unlock()
		tf.run(shows, config("arp = \"disabled\""), "apply -refresh-only -auto-approve")
		tf.contains(tf.run(shows, config("arp = \"disabled\""), "show"), "arp", "!by hand")
		tf.run(shows, config("arp = \"disabled\""), "destroy -auto-approve")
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
	const removal, none = "log = true -> false", "No changes"
	tf := testTerraform{t, t.TempDir()}
	tf.contains(tf.run(NewProviderServer, rule("log = false"), "apply -auto-approve"), "1 added")
	set(true, "")
	tf.contains(tf.run(NewProviderServer, rule("log = true"), "!apply -auto-approve"), "not now")
	set(false, "yes")
	tf.contains(tf.run(NewProviderServer, rule(""), "plan"), none)

	// One that it did not turn off is still a record.
	set(false, "no")
	tf.contains(tf.run(NewProviderServer, rule("log = true"), "apply -auto-approve"), "1 changed")
	tf.contains(tf.run(NewProviderServer, rule(""), "plan"), removal)
	set(true, "")
	tf.contains(tf.run(NewProviderServer, rule(""), "!apply -auto-approve"), "not now")
	set(false, "")
	tf.contains(tf.run(NewProviderServer, rule(""), "plan"), removal)
	tf.contains(tf.run(NewProviderServer, rule(""), "apply -auto-approve"), "1 changed")
	tf.contains(tf.run(NewProviderServer, rule(""), "plan"), none)

	// A false that it did not write is no record of a log that somebody turned on.
	set(false, "yes")
	set(true, "")
	tf.contains(tf.run(NewProviderServer, rule("log = false"), "!apply -auto-approve"), "not now")
	set(false, "")
	tf.contains(tf.run(NewProviderServer, rule(""), "plan"), none)

	// It leaves the record of a true from before as it is.
	tf.contains(tf.run(NewProviderServer, rule("log = true\n  comment = \"a\""), "apply -auto-approve"), "1 changed")
	set(true, "")
	tf.contains(tf.run(NewProviderServer, rule("log = false\n  comment = \"a\""), "!apply -auto-approve"), "not now")
	set(false, "")
	tf.contains(tf.run(NewProviderServer, rule("comment = \"a\""), "plan"), removal)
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
