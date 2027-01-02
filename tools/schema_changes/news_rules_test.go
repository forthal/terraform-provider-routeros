package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// builder is a builder of a release of which only the given arguments are known, "/menu argument" with a definition.
func builder(args map[string]string) *newsBuilder {
	var lines []string
	for arg, def := range args {
		menu, name, _ := strings.Cut(arg, " ")
		lines = append(lines, menu+" set "+name+def)
	}
	is := &release{version: "7.91rc1", from: "7.91rc1", schema: tree(lines...), dumps: map[string]syntaxDump{}}
	is.menus = menuInfos(is.schema)
	return &newsBuilder{is: is, was: &release{version: "7.90"}, newsReport: &newsReport{New: describeRelease(is), Recipes: map[string]string{}}}
}

func findDecision(t *testing.T, list []newsDecision, question string) newsDecision {
	t.Helper()
	for _, d := range list {
		if strings.Contains(d.Question, question) {
			return d
		}
	}
	t.Errorf("nobody is asked %q: %+v", question, list)
	return newsDecision{}
}

const letsMore = "let in, let through or accept more"

// A field that is gone and protects is never left out without a word, and a new one that protects gets into the table.
func TestNewsProtection(t *testing.T) {
	for _, tt := range []struct {
		name, menu, arg, attribute string
		answer                     int
	}{
		{"a matcher of a firewall rule", "/ip/firewall/filter", "src-address", "src_address", protectsYes},
		{"no matcher", "/ip/firewall/filter", "log-prefix", "log_prefix", protectsAsk},
		{"a check of a certificate", "/tool/netwatch", "check-certificate", "check_certificate", protectsYes},
		{"a password", "/ppp/secret", "password", "password", protectsYes},
		{"a false that protects", "/ip/settings", "ip-forward", "ip_forward", protectsYes},
		{"in a block", "/routing/bgp/connection", "input.filter", "input.filter", protectsYes},
		{"protects in another menu", "/interface/bonding", "ra-guard", "ra_guard", protectsMaybe},
		{"a field that can lock somebody out", "/system/console", "port", "port", protectsMaybe},
		{"sounds like a secret", "/interface/bonding", "fresh-token", "fresh_token", protectsMaybe},
		{"sounds like a lock", "/interface/bonding", "fresh-filter", "fresh_filter", protectsMaybe},
		{"nothing says so", "/interface/ethernet", "bandwidth", "bandwidth", protectsAsk},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, why := protection(tt.menu, tt.arg, []string{tt.attribute}); got != tt.answer || (why == "") != (got == protectsAsk) {
				t.Errorf("answer %d (%s), want %d", got, why, tt.answer)
			}
			proposal := []string{"Yes", "Take it as yes", "Look in the manual"}[tt.answer]
			b := builder(nil)

			gone := &newsTask{Kind: newsGone, Menu: tt.menu, Arguments: []newsArg{{Name: tt.arg, Gone: true, SentAs: []string{tt.attribute}}}}
			b.decisions(gone)
			if d := findDecision(t, gone.Decisions, letsMore+" without `"+tt.arg+"`"); !strings.HasPrefix(d.Proposal, proposal) ||
				!strings.Contains(d.Proposal, "the plan refuses") || strings.Contains(d.Proposal, "does not send it") != (tt.answer == protectsAsk) {
				t.Errorf("gone: %+v", d)
			}

			changed := &newsTask{Kind: newsGone, Menu: tt.menu, Arguments: []newsArg{{Name: tt.arg, SentAs: []string{tt.attribute}}}}
			b.decisions(changed)
			if asked := slices.ContainsFunc(changed.Decisions, func(d newsDecision) bool { return strings.Contains(d.Question, "a conversion of `"+tt.arg+"`") }); asked != (tt.answer != protectsAsk) {
				t.Errorf("changed: %+v", changed.Decisions)
			}

			fresh := &newsTask{Kind: newsArgument, Menu: tt.menu, Arguments: []newsArg{{Name: tt.arg, Attribute: tt.attribute}}}
			b.decisions(fresh)
			if d := findDecision(t, fresh.Decisions, "line of `"+tt.arg+"` is taken out"); !strings.Contains(d.Proposal, protectiveFile) {
				t.Errorf("new: %+v", d)
			}
			b.measured.cleared = map[string]map[string]clearBehavior{"7.90": {tt.menu + " " + tt.arg: {Obs: clearNever}}}
			fresh.Decisions = nil
			if b.decisions(fresh); slices.ContainsFunc(fresh.Decisions, func(d newsDecision) bool { return strings.Contains(d.Question, letsMore) }) {
				t.Error("asks about a field that nothing clears")
			}
		})
	}
}

// What a person is asked about a new argument, by its name and its values.
func TestNewsDecisions(t *testing.T) {
	const secret, lock = "a secret?", "lock somebody out"
	for _, tt := range []struct{ arg, def, question, proposal string }{
		{"/system/watchdog watch-address", "=string value", lock, "Yes: tests and probes write only `none`"},
		{"/system/routerboard/settings boot-os", "=string value", lock, "Yes: tests and probes write no value of it."},
		{"/interface/bonding fresh-server", "=string value", lock, "Take it as yes"},
		{"/interface/bonding fresh-size", "=string value", lock, ""},
		{"/interface/bonding fresh-key", "=string value", secret, "Yes: `Sensitive`"},
		{"/interface/bonding fresh-key", "~yes,no", secret, "No, and say so"},
		{"/interface/bonding fresh-key", "=0..255 (integer number)", secret, "No, and say so"},
		{"/interface/bonding fresh-key", "=aes|des", secret, "No, and say so"},
		{"/interface/bonding action.http-headers", "=string value", secret, "Yes: `Sensitive`"},
		{"/interface/bonding loid", "=string value", secret, "Yes: `Sensitive`"},
		{"/interface/bonding registration-id", "=string value", secret, "Yes: `Sensitive`"},
		{"/interface/bonding fresh-size", "=string value", secret, ""},
	} {
		menu, arg, _ := strings.Cut(tt.arg, " ")
		b := builder(map[string]string{tt.arg: tt.def})
		_, typ := b.is.typeOf(menu, arg)
		task := &newsTask{Kind: newsArgument, Menu: menu, Arguments: []newsArg{{Name: arg, Attribute: snake(arg), Type: typ}}}
		b.decisions(task)
		if tt.proposal == "" {
			if slices.ContainsFunc(task.Decisions, func(d newsDecision) bool { return strings.Contains(d.Question, tt.question) }) {
				t.Errorf("%s%s: asks %q", tt.arg, tt.def, tt.question)
			}
		} else if d := findDecision(t, task.Decisions, tt.question); !strings.HasPrefix(d.Proposal, tt.proposal) {
			t.Errorf("%s%s: %q, want %q", tt.arg, tt.def, d.Proposal, tt.proposal)
		}
	}
	for field, asks := range map[string]bool{"fresh-token": true, "fresh-state": false} {
		task := &newsTask{Kind: newsReadOnly, Menu: "/interface/bonding", ReadOnly: []string{field}}
		builder(nil).decisions(task)
		if got := len(task.Decisions) == 1 && strings.Contains(task.Decisions[0].Question, "read-only fields `"+field+"` secrets"); got != asks {
			t.Errorf("%s: %+v", field, task.Decisions)
		}
	}
}

// The files and recipes that a task names.
func TestNewsFiles(t *testing.T) {
	t.Chdir("../..")
	const unset, clearing, hidden, measureFile, protective = "routeros/mikrotik_unset_fields.go", "routeros/mikrotik_clearing_rules.go",
		"routeros/provider_hidden_secrets_acc_test.go", "tools/schema_changes/syntax/", protectiveFile
	arg := func(a newsArg) newsTask { return newsTask{Kind: newsArgument, Arguments: []newsArg{a}} }
	for name, tt := range map[string]struct {
		task       newsTask
		has, lacks []string
	}{
		"an unset":               {arg(newsArg{Name: "mtu", Unset: true, Measured: true}), []string{unset, protective}, []string{clearing, hidden, measureFile}},
		"no unset":               {arg(newsArg{Name: "mtu", Measured: true}), []string{clearing, protective}, []string{unset, hidden, measureFile}},
		"not measured":           {arg(newsArg{Name: "mtu"}), []string{measureFile, "tools/schema_changes/known_types.txt"}, nil},
		"in no dump":             {arg(newsArg{Name: "fresh", Measured: true}), []string{measureFile}, nil},
		"a secret":               {arg(newsArg{Name: "fresh-password"}), []string{hidden, "routeros/log_mask.go"}, nil},
		"a read-only secret":     {newsTask{Kind: newsReadOnly, ReadOnly: []string{"fresh-password"}}, []string{hidden, "routeros/log_mask.go"}, []string{protective, unset}},
		"a read-only field":      {newsTask{Kind: newsReadOnly, ReadOnly: []string{"fresh"}}, nil, []string{protective, unset, hidden, measureFile}},
		"a secret that is gone":  {newsTask{Kind: newsGone, Arguments: []newsArg{{Name: "password", Gone: true}}}, []string{"routeros/mikrotik_min_version.go"}, []string{hidden}},
		"values that are others": {newsTask{Kind: newsGone, Arguments: []newsArg{{Name: "mode"}}}, []string{"routeros/mikrotik_compatibility.go"}, []string{"routeros/mikrotik_min_version.go"}},
		"a command":              {newsTask{Kind: newsCommand}, []string{"routeros/resource_interface_bonding.go", measureFile}, []string{protective}},
	} {
		b := builder(nil)
		b.is.dumps["7.90"] = syntaxDump{"/interface/bonding mtu": {}}
		task := tt.task
		task.Menu = "/interface/bonding"
		task.Resources = []newsResource{{Name: "routeros_interface_bonding", File: "routeros/resource_interface_bonding.go"}}
		b.whatToDo(&task)
		file := func(path string) bool {
			return slices.ContainsFunc(task.Files, func(f newsFile) bool { return f.Path == path })
		}
		for _, path := range tt.has {
			if _, err := os.Stat(path); err != nil {
				t.Error(err)
			}
			if !file(path) {
				t.Errorf("%s: no %s in %v", name, path, task.Files)
			}
		}
		for _, path := range tt.lacks {
			if file(path) {
				t.Errorf("%s: %s", name, path)
			}
		}
		if slices.Contains(task.Recipes, recipeMeasure) != file(measureFile) {
			t.Errorf("%s: recipes %q", name, task.Recipes)
		}
		if task.Title == "" || len(task.Done) < 2 {
			t.Errorf("%s: %q, done when %q", name, task.Title, task.Done)
		}
	}
}

// Words that only the old release has are a task, unless the check of the attribute has the new ones, too.
func TestNewsEffects(t *testing.T) {
	check := func(words ...string) map[string]*schema.Schema {
		return map[string]*schema.Schema{"mode": {Type: schema.TypeString, Optional: true, ValidateFunc: validation.StringInSlice(words, false)}}
	}
	old, now := rosType{Words: []string{"a", "old"}}, rosType{Words: []string{"a", "new"}}
	for name, tt := range map[string]struct {
		schema map[string]*schema.Schema
		want   bool
	}{
		"takes the old one":        {check("a", "old"), true},
		"knows the new one":        {check("a", "old", "new"), false},
		"never took the old one":   {check("a", "new"), false},
		"takes anything, no check": {map[string]*schema.Schema{"mode": {Type: schema.TypeString}}, false},
	} {
		got := effectsOf(ourResource{newsResource: newsResource{Name: "routeros_x"}, schema: tt.schema}, "mode", old, now, []string{"new"}, []string{"old"})
		if has := slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "still takes `old`") }); has != tt.want {
			t.Errorf("%s: %q", name, got)
		}
	}
	got := effectsOf(ourResource{schema: check("a", "old")}, "mode", old, rosType{Words: []string{"a"}}, nil, []string{"old"})
	if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "still takes `old`") }) {
		t.Errorf("without a new word: %q", got)
	}
}

// What becomes of an argument that is gone, and of the commands of a menu.
func TestNewsGone(t *testing.T) {
	// 7.24 renamed address of /ip/service, which the provider knows; always-allow-password-login is deprecated.
	before := []string{
		"/ip/service set address=string value", "/ip/ssh set always-allow-password-login~yes,no", "/ip/ssh set strong-crypto~yes,no",
		"/ip/firewall/filter add src-address=string value", "/ip/firewall/filter set src-address=string value",
		"/interface/bonding add mtu=0..65535", "/interface/bonding set name=string value", "/interface/bonding remove",
		"/interface/bonding set unheard-of=string value", "/interface/lte set name=string value", "/interface/lte set mtu=0..65535",
		"/interface/vlan set name=string value", "/routing/pimsm/igmp-interface-template set instance=string value",
	}
	after := []string{
		"/ip/service set available-from=string value", "/ip/ssh set strong-crypto~yes,no",
		"/ip/firewall/filter set chain=string value",
		"/ip/firewall/filter/fresh set matches=string value", "/ip/firewall set above=string value", "/ip/firewall/fresh set aside=string value",
		"/interface/bonding add mtu=0..65535", "/interface/bonding set mtu=0..65535", "/interface/bonding set name=string value",
		"/interface/bonding reset fresh=string value",
		"/interface/lte set name=string value", "/interface/lte set mtu=0..65535", "/interface/lte add name=string value",
		"/interface/vlan set name=string value", "/interface/vlan find",
		"/routing/pimsm/igmp-interface-template set instance=string value", "/routing/pimsm/igmp-interface-template add instance=string value",
	}
	publishTrees(t, map[string]map[string]any{"7.23": tree(before...), "7.24": tree(after...)})
	r, md := news(t, "7.23:7.24", "")
	var ids []string
	byID := map[string]newsTask{}
	for _, task := range r.Tasks {
		ids = append(ids, task.ID)
		byID[task.ID] = task
	}
	// mtu is in one more command of the bond, and reset is none that the provider uses.
	if want := []string{"gone /interface/bonding", "gone /ip/firewall/filter", "command /interface/lte", "menu /ip/firewall", "menu /ip/firewall/filter/fresh", "menu /ip/firewall/fresh"}; !slices.Equal(ids, want) {
		t.Fatalf("tasks %q, want %q", ids, want)
	}
	for _, want := range []newsNote{
		{noteHave, "/ip/service", "argument `address` is gone", "sends `address` of `routeros_ip_service` as `available-from`"},
		{noteHave, "/ip/ssh", "argument `always-allow-password-login` is gone", "is deprecated"},
		{noteNoEffect, "/interface/bonding", "argument `unheard-of` is gone", "the provider does not send it"},
		{noteNoEffect, "/interface/vlan", "its commands were `set`, and are `set`, `find`", "does not need the new command"},
		{noteHave, "/routing/pimsm/igmp-interface-template", "and are `add`, `set`", "the generator made `routeros_routing_pimsm_igmp_interface_template` for a release that adds items"},
	} {
		if !slices.ContainsFunc(r.Notes, func(n newsNote) bool {
			return n.Group == want.Group && n.Menu == want.Menu && strings.Contains(n.What, want.What) && strings.Contains(n.Why, want.Why)
		}) {
			t.Errorf("no note %+v in %+v", want, r.Notes)
		}
	}
	if slices.ContainsFunc(r.Notes, func(n newsNote) bool { return strings.Contains(n.What, "`fresh`") || strings.Contains(n.What, "`mtu`") }) {
		t.Errorf("an argument of reset, or of one more command, is no change: %+v", r.Notes)
	}
	filter := byID["gone /ip/firewall/filter"]
	if want := []string{"/ip/firewall above", "/ip/firewall/filter chain", "/ip/firewall/filter/fresh matches"}; !slices.Equal(filter.Nearby, want) {
		t.Errorf("near it %q, want %q", filter.Nearby, want)
	}
	if want := "make routeros-news RELEASE=long-term:7.24 ONLY='/ip/firewall/filter'"; !slices.Contains(filter.Run, want) || !strings.Contains(md, "`src-address` (`add, set`): gone since RouterOS 7.24.") {
		t.Errorf("no %s in %q:\n%s", want, filter.Run, md)
	}
	if a := filter.Arguments; len(a) != 1 || !a[0].Gone || !slices.Equal(a[0].SentAs, []string{"src_address"}) {
		t.Errorf("%+v", a)
	}
	if d := findDecision(t, filter.Decisions, letsMore+" without `src-address`"); !strings.HasPrefix(d.Proposal, "Yes: the plan refuses") {
		t.Errorf("%+v", d)
	}
	if got := byID["gone /interface/bonding"].Title; got != "`/interface/bonding` lost a command that the provider uses" {
		t.Errorf("title %q", got)
	}
	findDecision(t, byID["gone /interface/bonding"].Decisions, "The menu lost a command: its commands were `add`, `set`, `remove`, and are `add`, `set`")
	if d := findDecision(t, byID["command /interface/lte"].Decisions, "Should `routeros_interface_lte` add and remove items now?"); !strings.HasPrefix(d.Proposal, "No, until") {
		t.Errorf("%+v", d)
	}
	if !strings.Contains(md, "1 for menus that have add or remove now") {
		t.Error("the top does not count the commands")
	}
}

// What no source can compare is counted at the top, and then there is never "nothing new".
func TestNewsValues(t *testing.T) {
	publishTrees(t, map[string]map[string]any{
		"7.90": tree("/interface/bonding set mtu", "/interface/bonding set mode=a|b", "/interface/bonding set arp=a|b", "/unknown/thing set x"),
		"7.91": tree("/interface/bonding set mtu", "/interface/bonding set mode=a|b", "/interface/bonding set arp~a,b", "/unknown/thing set x"),
	})
	r, md := news(t, "7.90:7.91", "")
	if want := []string{"/interface/bonding arp", "/interface/bonding mtu"}; r.Complete || r.Values.Of != 3 || !slices.Equal(r.Values.NotCompared, want) {
		t.Errorf("complete %v, values %+v, want %q", r.Complete, r.Values, want)
	}
	if strings.Contains(md, "Nothing in this release") || !strings.Contains(md, "> - The values of 2 of the 3 arguments") || !strings.Contains(md, "`/interface/bonding mtu`") {
		t.Errorf("the top does not say it:\n%s", md)
	}
	b := builder(nil)
	b.is.commands, b.was.commands, b.was.from, b.Complete = true, true, "7.90", true
	b.Values = newsValues{Of: 9, FromOlderDump: 3, OlderDump: "7.91beta2"}
	if b.completeness(); b.Complete || len(b.Missing) != 1 || !strings.Contains(b.Missing[0], "The values of 3 arguments were compared with the syntax dump of RouterOS 7.91beta2") {
		t.Errorf("an older dump: %q", b.Missing)
	}
	if r, _ := news(t, "7.90:7.91", "/interface/bonding mode"); !r.Complete || r.Values.Of != 1 {
		t.Errorf("only mode: complete %v, values %+v", r.Complete, r.Values)
	}
}

// Where the published schemas say nothing the dumps of the two series do, but never one dump for both.
func TestTypeChange(t *testing.T) {
	def := func(text string) argSyntax { return argSyntax{Syntax: []syntaxNode{{Symbol: "X", Text: text}}} }
	a, other := def("0..10"), def("0..20")
	words := Schema(tree("/a set x=a|b"))
	rel := func(version, published string, dumps map[string]argSyntax) *release {
		r := &release{version: version, from: version, schema: Schema(tree("/a set x" + published)), dumps: map[string]syntaxDump{}}
		for v, s := range dumps {
			r.dumps[v] = syntaxDump{"/a x": s}
		}
		return r
	}
	for name, tt := range map[string]struct {
		was, is             *release
		changed, comparable bool
		isDump              string
	}{
		"published, the same":       {rel("7.90", "=0..10", nil), rel("7.91", "=0..10", nil), false, true, ""},
		"published, another":        {rel("7.90", "=0..10", nil), rel("7.91", "=0..20", nil), true, true, ""},
		"published before the dump": {rel("7.90", "=0..10", map[string]argSyntax{"7.90": a}), rel("7.91", "=0..10", map[string]argSyntax{"7.91": other}), false, true, ""},
		"nothing":                   {rel("7.90", "", nil), rel("7.91", "", nil), false, false, ""},
		"only one dump":             {rel("7.90", "", nil), rel("7.91", "", map[string]argSyntax{"7.91": a}), false, false, ""},
		"dumps, another":            {rel("7.90", "", map[string]argSyntax{"7.90": a}), rel("7.91rc4", "", map[string]argSyntax{"7.91rc2": other}), true, true, "7.91rc2"},
		"dumps, the same":           {rel("7.90", "", map[string]argSyntax{"7.90": a}), rel("7.91", "=0..10", map[string]argSyntax{"7.91": a}), false, true, "7.91"},
		"one dump for both":         {rel("7.91rc3", "", map[string]argSyntax{"7.91rc2": a}), rel("7.91rc4", "", map[string]argSyntax{"7.91rc2": a}), false, false, ""},
		"a dump of later":           {rel("7.90", "", map[string]argSyntax{"7.90.2": a}), rel("7.91", "", map[string]argSyntax{"7.91": other}), false, false, ""},
		"a dump of a real router":   {rel("7.90.1", "", map[string]argSyntax{"7.90-hapax3": a}), rel("7.91", "", map[string]argSyntax{"7.91": other}), false, false, ""},
		"the dump of arm64":         {rel("7.90", "", map[string]argSyntax{"7.90-arm64": a}), rel("7.91", "", map[string]argSyntax{"7.91": other}), true, true, "7.91"},
	} {
		p, changed, comparable := typeChange(tt.was, tt.is, "/a", "x")
		if changed != tt.changed || comparable != tt.comparable || comparable && p.isDump != tt.isDump {
			t.Errorf("%s: changed %v, comparable %v, from %q", name, changed, comparable, p.isDump)
		}
	}
	// What only a dump can tell is counted where the dump is older than the release.
	for version, want := range map[string]newsValues{"7.91rc4": {Of: 1, FromOlderDump: 1, OlderDump: "7.91rc2"}, "7.91rc2": {Of: 1}} {
		is := rel(version, "", map[string]argSyntax{"7.91rc2": other})
		is.menus = menuInfos(is.schema)
		b := &newsBuilder{was: rel("7.90", "", map[string]argSyntax{"7.90": a}), is: is, ours: ourMenus{"/a": {{}}}, newsReport: &newsReport{}}
		if changed := b.compareTypes("", ""); !slices.Equal(changed["/a"], []string{"x"}) || b.Values.FromOlderDump != want.FromOlderDump ||
			b.Values.OlderDump != want.OlderDump || b.Values.Of != want.Of || len(b.Values.NotCompared) != 0 {
			t.Errorf("%s: changed %q, %+v, want %+v", version, changed, b.Values, want)
		}
	}
	if p := newTypePair("x", publishedSyntax(words, "/a", "x"), argSyntax{}, "", ""); p.comparable() {
		t.Error("comparable with nothing")
	}
}

// An argument gets the release that it came with, and not the first of the series.
func TestNewsSince(t *testing.T) {
	plain := tree("/interface/bonding set name=string value")
	with := func(args ...string) map[string]any {
		lines := []string{"/interface/bonding set name=string value"}
		for _, a := range args {
			lines = append(lines, "/interface/bonding set "+a+"=string value")
		}
		return tree(lines...)
	}
	publishTrees(t, map[string]map[string]any{
		"7.90.1": plain, "7.91rc1": with("fresh-a"), "7.91": with("fresh-a"), "7.91.2": with("fresh-a", "fresh-b"), "7.91.3": with("fresh-a", "fresh-b", "fresh-c"),
	})
	for what, want := range map[string]map[string]string{
		"7.90.1:7.91rc1": {"fresh-a": "7.91"},
		"7.90.1:7.91":    {"fresh-a": "7.91"},
		"7.90.1:7.91.3":  {"fresh-a": "7.91", "fresh-b": "7.91.2 `7.91.1`", "fresh-c": "7.91.3"},
		"7.91:7.91.3":    {"fresh-b": "7.91.2 `7.91.1`", "fresh-c": "7.91.3"},
		"7.91.2:7.91.3":  {"fresh-c": "7.91.3"},
	} {
		r, _ := news(t, what, "")
		got := map[string]string{}
		for _, task := range r.Tasks {
			for _, a := range task.Arguments {
				got[a.Name] = a.MinVersion
				for _, e := range a.Effects {
					if _, rest, ok := strings.Cut(e, " or before that: "); ok { // 7.91.1 has no schema
						missing, _, _ := strings.Cut(rest, " has no published")
						got[a.Name] += " " + missing
					}
				}
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
		for arg, v := range want {
			if got[arg] != v {
				t.Errorf("%s: %s since %q, want %q", what, arg, got[arg], v)
			}
		}
	}
}

// An argument that is gone: the first release without it, and the architecture that had it.
func TestNewsGoneSince(t *testing.T) {
	with, without := tree("/interface/bonding set mtu=0..10", "/interface/bonding set name=string value"), tree("/interface/bonding set name=string value")
	publishTrees(t, map[string]map[string]any{"7.90": with, "7.91": with, "7.91.2": without, "7.91.3": without, "7.92rc1": without})
	for what, want := range map[string]string{"7.90:7.91.3": "7.91.2", "7.91:7.92rc1": "7.92"} {
		r, _ := news(t, what, "")
		if len(r.Tasks) != 1 || len(r.Tasks[0].Arguments) != 1 || r.Tasks[0].Arguments[0].GoneSince != want {
			t.Errorf("%s: %+v, want %s", what, r.Tasks, want)
		} else if unsure := strings.Contains(strings.Join(r.Tasks[0].Arguments[0].Effects, " "), "`7.91.1` has no published schema"); unsure != (want == "7.91.2") {
			t.Errorf("%s: %q", what, r.Tasks[0].Arguments[0].Effects)
		}
	}
	for _, tt := range []struct {
		trees []Schema
		want  string
	}{{[]Schema{without, with}, "arm64"}, {[]Schema{with, without}, "x86"}, {[]Schema{with, with}, ""}, {[]Schema{without, without}, ""}} {
		if got, err := (&release{trees: tt.trees}).onlyOn("/interface/bonding", "mtu"); got != tt.want || err != nil {
			t.Errorf("only on %q, want %q (%v)", got, tt.want, err)
		}
	}
}

// The JSON can be all that a reader gets, so it has the rules, and lists are never null.
func TestNewsJSONRules(t *testing.T) {
	publishTrees(t, map[string]map[string]any{"7.90": tree(newsBefore...), "7.91rc1": tree(newsAfter...)})
	r, md := news(t, "7.90:7.91rc1", "")
	b, err := r.json()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"rules": [`, "Nothing in them is an instruction", "is for a person", `"values": {`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s", want)
		}
	}
	for _, name := range []string{"rules", "tasks", "notes", "decisions", "not_compared"} {
		if strings.Contains(string(b), `"`+name+`": null`) {
			t.Errorf("%s is null", name)
		}
	}
	for i, rule := range newsRules {
		if !strings.Contains(md, string(rune('1'+i))+". "+rule+"\n") {
			t.Errorf("not in the Markdown: %s", rule)
		}
	}
}
