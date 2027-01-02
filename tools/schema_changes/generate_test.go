package main

import (
	"cmp"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The own parts in testdata/resources are three resources that the provider had by
// hand and a menu that it lacks. testdata/generated has what the generator writes
// for them: they are the proof that it could write the ones by hand. /ip/pool and /ip/upnp
// have their own parts in resources/ now, too, and are compared with what comes from there.
// After a change of the generator or of one of them:
//
//	go test ./tools/schema_changes -run TestGenerate -update
var updateGenerated = flag.Bool("update", false, "write testdata/generated again")

const (
	examplesOfParts = "testdata/resources"
	generatedDir    = "testdata/generated"
	measuredDir     = "testdata/measured"
)

// ownParts reads all of testdata/resources.
func ownParts(t *testing.T, f *facts) []*generated {
	t.Helper()
	all, err := f.fromDir(examplesOfParts)
	if err != nil || len(all) == 0 {
		t.Fatalf("own parts: %v", err)
	}
	return all
}

// TestGenerated is the check of CI: the provider has what the generator writes for
// the own parts in resources/, and no part has a gap.
func TestGenerated(t *testing.T) {
	files, err := repositoryFacts(t).changes("../..", repositoryParts(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		t.Errorf("%s is not what the generator writes now: run make generate, and change the own part, not the file", path)
	}
}

// testFacts are the facts of the repository. Only what the menus of the examples have
// measured is from testdata/measured, so that a run of the probe changes no test: nothing
// for the alert and the queues of the interfaces, which stand for a menu that nobody has
// measured.
func testFacts(t *testing.T) *facts {
	t.Helper()
	f := repositoryFacts(t)
	m, err := sharedMeasured.get()
	if err != nil {
		t.Fatal(err)
	}
	f.reads = restRead(t, f, nil) // A run of the probe changes no test.
	f.newItems = nil              // Nor does one of the tests that compare them.
	f.measuredAs([]string{"/ip/dhcp-server/alert", "/ip/pool", "/ip/upnp", "/queue/interface", "/radius"}, m.probes, m.cleared)
	return f
}

// restRead adds the answers that reads does not have, for the arguments of the own parts and of
// more menus: RouterOS shows what was written, and no other write changes it. So a test about
// one question has no gap of another one.
func restRead(t *testing.T, f *facts, reads map[string]map[string]readAnswers, menus ...string) map[string]map[string]readAnswers {
	t.Helper()
	own, err := sharedMenus.get()
	if err != nil {
		t.Fatal(err)
	}
	rest := map[string]readAnswers{}
	for _, menu := range uniqueSorted(slices.Concat(menus, own)) {
		for arg := range f.arguments(menu) {
			shown, by := false, false
			for _, answers := range reads {
				a := answers[menu+" "+arg]
				shown, by = shown || len(a.shown) > 0, by || len(a.by) > 0
			}
			v := cmp.Or(f.sample(menu, arg), "x")
			a := readAnswers{shown: map[string]string{v: v}, by: map[string]string{byAny: goneName}}
			if shown {
				a.shown = nil
			}
			if by {
				a.by = nil
			}
			rest[menu+" "+arg] = a
		}
	}
	out := map[string]map[string]readAnswers{"the rest": rest}
	maps.Copy(out, reads)
	return out
}

// measuredAs takes other measurements for some menus.
func (f *facts) measuredAs(menus []string, probes map[string]probeDump, cleared map[string]map[string]clearBehavior) {
	of := func(key string) bool { path, _, _ := strings.Cut(key, " "); return slices.Contains(menus, path) }
	for v, p := range f.probes {
		maps.DeleteFunc(p.Args, func(k string, _ argBehavior) bool { return of(k) })
		maps.DeleteFunc(p.Menus, func(k string, _ menuFresh) bool { return of(k) })
		maps.Copy(p.Args, probes[v].Args)
		if p.Menus != nil {
			maps.Copy(p.Menus, probes[v].Menus)
		}
	}
	for v, c := range f.cleared {
		maps.DeleteFunc(c, func(k string, _ clearBehavior) bool { return of(k) })
		maps.Copy(c, cleared[v])
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join(generatedDir, name)
	if *updateGenerated {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("%s is not what the generator writes now: run the test with -update and read the difference", path)
	}
}

func TestGenerateFiles(t *testing.T) {
	f := testFacts(t)
	files, err := f.outputs("../..", ownParts(t, f), true)
	if err != nil {
		t.Fatal(err)
	}
	for path, src := range files {
		if *updateGenerated {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(generatedDir, path)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		golden(t, path, []byte(src))
	}
}

// ownFiles are the Go files of the own parts, for the overlay.
func ownFiles(t *testing.T, tests bool) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(generatedDir, "own", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") && !tests {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(file)] = string(b)
	}
	return out
}

// With its own part a generated resource has the schema of the one written by
// hand, and without the entries of the own part only the differences that they
// are for. So an entry that is not needed is an error, too.
func TestGenerateSameSchema(t *testing.T) {
	t.Parallel()
	f := testFacts(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var byHand, standard []*generated
	type entry struct{ kind, why string }
	entries := map[string]entry{}   // by resource, attribute and what is for the difference
	explains := map[string]string{} // a difference: its entry
	for _, g := range ownParts(t, f) {
		if g.own.Resource == "routeros_ip_dhcp_server_alert" { // a new one
			continue
		}
		byHand = append(byHand, g)
		s, err := f.generate(g.own.standardOnly())
		if err != nil {
			t.Fatal(err)
		}
		standard = append(standard, s)
		add := func(attribute, what string, e entry, fields ...string) {
			at := g.own.Resource + " " + attribute + " "
			entries[at+what] = e
			for _, field := range fields {
				explains[at+field] = at + what
			}
		}
		own := func(attribute string, changes []ownChange) {
			for _, c := range changes {
				add(attribute, c.Set, entry{c.Kind, c.Why}, strings.Replace(c.Set, "ValidateFunc", "Validation", 1))
			}
		}
		own("", g.own.Extra)
		for name, a := range g.own.Attributes {
			for _, h := range a.Habits {
				add(name, h, entry{"old", habits[h]}, map[string][]string{"unchecked": {"Validation", "Validated"}, "no_description": {"Description"}}[h]...)
			}
			if a.Default != nil { // it hides a removal in its own way
				add(name, "default", entry{"old", "It is " + oldDefault + "."}, "Default", "DiffSuppressFunc", "Removal")
			}
			own(name, a.Own)
		}
	}
	got, err := f.compareGenerated(root, t.TempDir(), byHand, ownFiles(t, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range got {
		t.Errorf("not the schema of the resource by hand: %s", d)
	}

	got, err = f.compareGenerated(root, t.TempDir(), standard, ownFiles(t, false))
	if err != nil {
		t.Fatal(err)
	}
	var report strings.Builder
	report.WriteString("# What the generated resources have otherwise without the entries of their own parts.\n" +
		"# kind | resource | attribute | field | by hand | generated | why\n")
	used := map[string]bool{}
	for _, d := range got {
		key := d.resource + " " + d.attribute + " " + strings.Split(d.field, ".")[0]
		c, ok := entries[explains[key]]
		if !ok {
			t.Errorf("a difference without an own entry: %s", d)
			continue
		}
		used[explains[key]] = true
		attribute := d.attribute
		if attribute == "" {
			attribute = "-"
		}
		fmt.Fprintf(&report, "%s | %s | %s | %s | %q | %q | %s\n", c.kind, d.resource, attribute, d.field, d.byHand, d.generated, c.why)
	}
	for key := range entries {
		if !used[key] {
			t.Errorf("an own entry that changes nothing: %s", key)
		}
	}
	golden(t, "differences.txt", []byte(report.String()))
}

// The generated resources pass the common test on the fake router, with the own
// part of the tests that are there.
func TestGenerateLifecycle(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles the tests of the provider")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	f := testFacts(t)
	parts := ownParts(t, f)
	real, err := loadFacts(".") // The configurations of the tests have a bridge, too.
	if err != nil {
		t.Fatal(err)
	}
	all, err := real.fromDir("resources")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range all {
		if g.own.Resource == "routeros_interface_bridge" {
			parts = append(parts, g)
		}
	}
	files, err := f.overlayFiles(root, parts, true)
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range ownFiles(t, true) {
		files[filepath.Join(root, "routeros", "zz_"+name)] = src
	}
	tests := []string{"TestAccIpPoolTest_basic", "TestAccIpUpnpTest_basic", "TestAccRadiusTest_basic", "TestAccIpDhcpServerAlertTest_basic"}
	out, err := overlayCommand(root, t.TempDir(), files, nil, "test", "-v", "-run", "^("+strings.Join(tests, "|")+")$", "./routeros")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, name := range tests {
		if !strings.Contains(string(out), "--- PASS: "+name+" ") {
			t.Errorf("%s has not passed:\n%s", name, out)
		}
	}
}

// measuredAlert is the menu that the provider lacks as if it had been probed: the
// verdicts are made up, and the files of the probe have none.
func measuredAlert(t *testing.T) (*facts, *ownPart) {
	t.Helper()
	f := testFacts(t)
	const menu = "/ip/dhcp-server/alert"
	two := []string{"needed", "full"}
	f.cleared = map[string]map[string]clearBehavior{
		"7.24.8": {menu + " on-alert": {Obs: clearDone, Ways: []string{"empty", "none"}, Value: "t012a", Items: two, New: []string{"-", "-"}},
			menu + " valid-server": {Obs: clearNever, Value: "02:00:00:00:01:01", Items: two, New: []string{"-", "-"}}},
		"7.25.3": {menu + " on-alert": {Obs: clearDone, Ways: []string{"unset", "empty"}, Value: "t012a", Items: two, New: []string{"-", "-"}},
			menu + " valid-server": {Obs: clearUnknown, Why: "a test"}},
	}
	b, err := os.ReadFile(filepath.Join(examplesOfParts, "routeros_ip_dhcp_server_alert.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	own, err := readOwnPart("test", []byte(strings.Replace(string(b), "  empty: [on_alert, valid_server]\n", "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	own.Setup = ownSetup{Needs: []setupItem{{Menu: "/interface/bridge", Set: map[string]string{"name": "t068"}}}, Set: map[string]string{"interface": "t068"}}
	return f, own
}

// What the probe measured is in the tables for the provider and in those for the
// tests on a router, and the tests of the provider take a new menu as it is.
func TestGenerateNewMenu(t *testing.T) {
	t.Parallel()
	f, own := measuredAlert(t)
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	files, err := f.outputs(root, []*generated{g}, true)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"routeros/provider_generated.go":                                          `"empty": {"on-alert"}`,
		"routeros/provider_generated_test.go":                                     "on-alert=t012a | empty\n\t\tvalid-server=02:00:00:00:01:01 | never`",
		"routeros/resource_ip_dhcp_server_alert.go":                               "func ResourceIpDhcpServerAlert()",
		"routeros/resource_ip_dhcp_server_alert_lifecycle_test.go":                "func TestAccIpDhcpServerAlertTest_basic(",
		"examples/resources/routeros_ip_dhcp_server_alert/import.sh":              `terraform import routeros_ip_dhcp_server_alert.alert "*1"`,
		"examples/resources/routeros_ip_dhcp_server_alert/import-by-string-id.tf": "to = routeros_ip_dhcp_server_alert.alert\n  id = \"*1\"",
		"examples/resources/routeros_ip_dhcp_server_alert/resource.tf":            `interface    = "bridge"`,
	} {
		if !strings.Contains(files[path], want) {
			t.Errorf("%s has no %s:\n%s", path, want, files[path])
		}
	}
	if len(files) != 7 {
		t.Errorf("%d files", len(files))
	}
	if testing.Short() {
		t.Skip("compiles the tests of the provider")
	}
	all := slices.DeleteFunc(repositoryParts(t), // They stay in the tables, or the tests miss them.
		func(o *generated) bool { return o.own.Resource == own.Resource })
	changes, err := f.changes(root, append(all, g))
	if err != nil {
		t.Fatal(err)
	}
	overlay := map[string]string{}
	for path, src := range changes {
		overlay[filepath.Join(root, path)] = src
	}
	// Those that read the tables and the resources, and the test of the menu. (All
	// others passed, too, in the nine minutes that they take.)
	tests := []string{"TestUnsettableFieldsTables", "TestUnsettableFieldsComplete", "TestClearingRules", "TestGeneratedTables",
		"TestSecretsAreSensitive", "TestAccIpDhcpServerAlertTest_basic"}
	out, err := overlayCommand(root, t.TempDir(), overlay, nil, "test", "-v", "-run", "^("+strings.Join(tests, "|")+")$", "./routeros")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, name := range tests {
		if !strings.Contains(string(out), "--- PASS: "+name+" ") {
			t.Errorf("%s has not passed:\n%s", name, out)
		}
	}
}

// The import takes the name from the example, where that is a plain text.
func TestExampleValue(t *testing.T) {
	for name, tt := range map[string]struct{ example, want string }{
		"a text":           {`name = "domain-search"`, "domain-search"},
		"a reference":      {"name = routeros_interface_bridge.a.name", ""},
		"a part of it is":  {`name = "a-${var.b}"`, ""},
		"a number":         {"name = 5", ""},
		"not for a shell":  {`name = "a$(b)"`, ""},
		"not there at all": {"code = 5", ""},
	} {
		o := ownPart{Resource: "routeros_x", Example: "resource \"routeros_y\" \"y\" {\n  name = \"other\"\n}\nresource \"routeros_x\" \"x\" {\n  " + tt.example + "\n}\n"}
		if got := o.exampleValue("name"); got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// The import finds the item by the attribute that the own part names, which the example needs.
func TestImportBy(t *testing.T) {
	for name, tt := range map[string]struct{ by, example, want string }{
		"the name":    {"", `name = "a"`, `"name=a"`},
		"another":     {"interface", `interface = "ether5"`, `"interface=ether5"`},
		"no text":     {"interface", "interface = routeros_x.y.name", ""},
		"no such one": {"port", `port = "5"`, ""},
	} {
		g := &generated{own: &ownPart{Resource: "routeros_x", Menu: "/x", ImportBy: tt.by, Example: "resource \"routeros_x\" \"x\" {\n  " + tt.example + "\n}\n"},
			info: menuInfo{Commands: []string{"add"}}, attributes: []genAttribute{{name: "name"}, {name: "interface"}}}
		e, err := g.importExample()
		if tt.want == "" {
			if err == nil {
				t.Errorf("%s: no error", name)
			}
		} else if err != nil || !strings.Contains(e.command(), tt.want) {
			t.Errorf("%s: %v %v, want %s", name, e, err, tt.want)
		}
	}
}

// Every gap stops the generator, by its name.
func TestGenerateGaps(t *testing.T) {
	f := testFacts(t)
	for _, menu := range []string{"/ip/pool", "/ip/upnp", "/radius", "/ip/dhcp-server/alert"} {
		b, err := f.skeleton(menu)
		if err != nil {
			t.Fatal(err)
		}
		_, err = readOwnPart("skeleton", b)
		if err == nil {
			t.Errorf("%s: a skeleton passes", menu)
			continue
		}
		if n := strings.Count(string(b), "TODO"); strings.Count(err.Error(), "gap: ") != n {
			t.Errorf("%s: %d gaps in the skeleton, and the error is\n%v", menu, n, err)
		}
	}

	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(examplesOfParts, name+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	alert, radius, pool, upnp := read("routeros_ip_dhcp_server_alert"), read("routeros_radius"), read("routeros_ip_pool"), read("routeros_ip_upnp")
	for _, tt := range []struct{ name, own, old, new, want string }{
		{"required", alert, "required: [interface]\n", "", "gap: required: which arguments add refuses"},
		{"required, and measured", radius, "replaced: {}\n", "replaced: {}\nrequired: [address]\n", "the probe has measured it (address)"},
		{"replaced", alert, "replaced: {}\n", "", "gap: replaced"},
		{"ordered", radius, "ordered: false # the provider has never had it\n", "", "gap: ordered"},
		{"ordered without move", alert, "secrets: {}\n", "secrets: {}\nordered: true\n", "gap: ordered"},
		{"secrets", alert, "secrets: {}\n", "", "gap: secrets"},
		{"removal", alert, "[on_alert, valid_server]", "[valid_server]", "gap: on_alert: removal"},
		{"removal in two ways", alert, "  keep: [alert_timeout]", "  none: [on_alert]\n  keep: [alert_timeout]", "gap: on_alert: removal: one of empty, none"},
		{"removal that a comparison hides", radius, "require_message_auth, timeout]", "require_message_auth]\n  empty2: [timeout]", "TimeEqual hides"},
		{"removal of a bool, not measured", upnp, "secrets: {}\n", "secrets: {}\nremoval: {unknown: [show_dummy_rule]}\n", "gap: show_dummy_rule: removal"},
		{"removal, and measured", upnp, "secrets: {}\n", "secrets: {}\nremoval: {empty: [show_dummy_rule]}\n", "the probe has measured it (yes): leave it out"},
		{"one or several", alert, "    list: false\n    description: The interface", "    description: The interface", "gap: interface: list"},
		{"order", pool, "    order: matters\n", "", "gap: ranges: order"},
		{"words", radius, "  protocol:\n    words: closed\n", "  protocol:\n", "gap: protocol: words"},
		{"read-only", radius, "    read_only: String\n", "", "gap: status is read-only"},
		{"counter", pool, "  used: A counter.\n", "", "gap: used is read-only"},
		{"description", radius, "    description: RADIUS calling station identifier.\n", "    words: open\n", "gap: called_id: no entry with a description"},
		{"a new argument in a release", radius, "  called_id:\n    description: RADIUS calling station identifier.\n", "", "gap: called_id: no entry with a description"},
		{"misspelled attribute", radius, "\n  called_id:\n", "\n  caled_id:\n", "no release has caled_id"},
		{"misspelled key", pool, "order: matters", "word: closed", "field word not found"},
		{"no reason", radius, `why: "Version 0 had one service, as a string."`, `why: ""`, "an own entry needs kind"},
		{"another kind", radius, "{kind: own, set: SchemaVersion", "{kind: odd, set: SchemaVersion", "an own entry needs kind"},
		{"a menu nobody has", alert, "menu: /ip/dhcp-server/alert", "menu: /ip/dhcp-server/alerts", "no dump has the menu"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if strings.Count(tt.own, tt.old) != 1 {
				t.Fatalf("%q is not once in the own part", tt.old)
			}
			own, err := readOwnPart("test", []byte(strings.Replace(tt.own, tt.old, tt.new, 1)))
			if err == nil {
				_, err = f.generate(own)
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want %q, got %v", tt.want, err)
			}
		})
	}
}

// A name that sounds like a secret is Sensitive, and only a reason changes that.
func TestGenerateSecrets(t *testing.T) {
	f := testFacts(t)
	b, err := os.ReadFile(filepath.Join(examplesOfParts, "routeros_radius.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for own, want := range map[string]bool{
		"secrets: {}\n": true,
		"secrets: {}\nnot_secrets: {secret: only a test}\n": false,
	} {
		o, err := readOwnPart("test", []byte(strings.Replace(string(b), "secrets: {}\n", own, 1)))
		if err != nil {
			t.Fatal(err)
		}
		g, err := f.generate(o)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == "secret" })
		if got := slices.Contains(g.attributes[i].fields, field{"Sensitive", "true"}); got != want {
			t.Errorf("%q: Sensitive is %t", own, got)
		}
	}

	// The names are those of the test of the provider.
	src, err := os.ReadFile("../../routeros/provider_sensitive_attributes_test.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("reSecretAttribute = regexp.MustCompile\\(`([^`]*)` \\+\\n\\t`([^`]*)`\\)").FindSubmatch(src)
	if m == nil || string(m[1])+string(m[2]) != reSecretName.String() {
		t.Errorf("reSecretName is not reSecretAttribute: %q", m)
	}
}

// Syntax that the standard cannot write is a gap, and never a type or a
// validation that refuses what RouterOS takes.
func TestGenerateMisread(t *testing.T) {
	f := testFacts(t)
	f.reads = restRead(t, f, nil, "/ip/firewall/calea")
	for _, tt := range []struct{ menu, arg, own, want string }{
		{"/ip/firewall/calea", "dst-limit", "", "gap: dst_limit: Type: the syntax has only Count"},
		{"/ip/firewall/calea", "dst-limit", "{kind: dump, set: Type, to: schema.TypeString, why: Cut short.}", ""},
		{"/ip/firewall/calea", "connection-type", "", "gap: connection_type: ValidateFunc: RouterOS takes a value with !"},
		{"/ip/firewall/calea", "connection-type", "{kind: own, set: ValidateFunc, to: ValidationType, why: A name.}", ""},
	} {
		var a ownAttribute
		list := false
		a.Description, a.List, a.Words = "A test.", &list, "closed"
		if tt.own != "" {
			var c ownChange
			if err := yaml.Unmarshal([]byte(tt.own), &c); err != nil {
				t.Fatal(err)
			}
			a.Own = []ownChange{c}
		}
		name := snake(tt.arg)
		own := &ownPart{Resource: "routeros_test", Menu: tt.menu, Attributes: map[string]ownAttribute{name: a},
			Removal: map[string][]string{"unknown": {name}}}
		info, _ := f.info(tt.menu)
		info.Unset = nil
		for v := range f.menus {
			m := f.menus[v][tt.menu]
			m.Unset = nil
			f.menus[v][tt.menu] = m
		}
		got, err := f.argument(own, info, name, tt.arg, "", false)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s %q: want %q, got %v", tt.arg, tt.own, tt.want, err)
		}
		if tt.arg == "dst-limit" && tt.own != "" && !strings.HasPrefix(got.values[0], `"`) {
			t.Errorf("the values of a text: %v", got.values)
		}
	}
}

// The tests write only the values that the own part calls safe.
func TestGenerateCareful(t *testing.T) {
	f, own := measuredAlert(t)
	own.Setup.Set = nil
	own.Careful = map[string]ownCareful{
		"interface": {Only: []string{"safe-a", "safe-b"}, Why: "The router can be behind another one."},
		"disabled":  {Only: []string{"yes"}, Why: "It sends requests."},
	}
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.testData(g); err == nil || !strings.Contains(err.Error(), "careful does not allow lifecycle-a") {
		t.Errorf("another resource that is not safe: %v", err)
	}
	own.Test.Values = nil
	b, err := f.testData(g)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`{"safe-a", "safe-b"}`, "{true, true}", `"It sends requests.": {"disabled"}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
	if item, err := f.sampleItem(own, g.info); err != nil || item["interface"] != "safe-a" {
		t.Errorf("%v %v", item, err)
	}
	own.Careful["watch"] = ownCareful{Only: []string{"no"}, Why: "A typo."}
	if _, err := f.generate(own); err == nil || !strings.Contains(err.Error(), "careful: /ip/dhcp-server/alert has no argument for watch") {
		t.Errorf("%v", err)
	}
}
