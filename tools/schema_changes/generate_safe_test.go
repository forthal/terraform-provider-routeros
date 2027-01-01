package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// What is careful reaches no step of a generated test, whichever part of the own
// part it is from. Here interface is safe with safe-a and safe-b, and with ether1
// while the item is disabled.
func TestSafeSteps(t *testing.T) {
	const (
		off = "values: {disabled: [true, true]"
		why = ", why: A test."
	)
	for name, tt := range map[string]struct{ test, want string }{
		"nothing":                         {"{}", ""},
		"safe values":                     {off + ", interface: [safe-b, safe-a]}\nfixed: {disabled: A test.}", ""},
		"another one":                     {off + ", interface: [safe-b, other]}\nfixed: {disabled: A test.}", "does not allow other"},
		"while it is disabled":            {off + ", interface: [safe-b, ether1]}\nfixed: {disabled: A test.}", ""},
		"enabled in a step":               {"values: {disabled: [true, false], interface: [safe-b, ether1]}", "ether1 while the item is enabled"},
		"disabled and nobody knows":       {"values: {interface: [safe-b, ether1]}\nuntested: {disabled: A test.}", "ether1 while the item is enabled"},
		"enabled from a release":          {off + ", interface: [safe-b, ether1]}\nfixed: {disabled: A test.}\nfrom: [{release: 7.26, values: {disabled: [false, false]}" + why + "}]", "test.from 7.26: interface: careful does not allow ether1 while"},
		"a value from a release":          {off + "}\nfixed: {disabled: A test.}\nfrom: [{release: 7.26, values: {interface: [safe-a, other]}" + why + "}]", "test.from 7.26: interface: careful does not allow other"},
		"both, from two releases":         {off + "}\nfixed: {disabled: A test.}\nfrom: [{release: 7.25, values: {interface: [safe-a, ether1]}" + why + "}, {release: 7.26, values: {disabled: [false, false]}" + why + "}]", "test.from 7.26: interface: careful does not allow ether1 while"},
		"enabled before the import":       {off + ", interface: [safe-b, ether1]}\nfixed: {disabled: A test.}\nbefore_import: [{values: {disabled: false}" + why + "}]", "step 1: interface: careful does not allow ether1 while"},
		"left out before the import":      {off + ", interface: [safe-b, ether1]}\nfixed: {disabled: A test.}\nbefore_import: [{values: {disabled: null}" + why + "}]", "step 1: interface: careful does not allow ether1 while"},
		"enabled there, with a safe one":  {off + ", interface: [safe-b, ether1]}\nfixed: {disabled: A test.}\nbefore_import: [{values: {disabled: false, interface: safe-a}" + why + "}]", ""},
		"a value before the import":       {off + "}\nfixed: {disabled: A test.}\nbefore_import: [{values: {interface: other}" + why + "}]", "step 1: interface: careful does not allow other"},
		"apart, enabled next to it":       {off + "}\nfixed: {disabled: A test.}\napart: [{with: {disabled: false}, values: {interface: [safe-a, ether1]}" + why + "}]", "entry 1: interface: careful does not allow ether1 while"},
		"apart, enabled in its values":    {off + "}\nfixed: {disabled: A test.}\napart: [{values: {disabled: [true, false], interface: [safe-a, ether1]}" + why + "}]", "does not allow ether1 while"},
		"apart, disabled as in the other": {off + "}\nfixed: {disabled: A test.}\napart: [{values: {interface: [safe-a, ether1]}" + why + "}]", ""},
		"apart, what add requires":        {off + ", interface: [ether1, safe-a]}\nfixed: {disabled: A test.}\napart: [{with: {disabled: false}, values: {comment: [a, b]}" + why + "}]", "entry 1: interface: careful does not allow ether1 while"},
		"spelled":                         {off + "}\nfixed: {disabled: A test.}\nspelled: {interface: {as: other" + why + "}}", "does not allow other"},
		"another resource":                {off + ", interface: [{ref: routeros_x.a.name, is: safe-a}, {ref: routeros_x.b.name, is: other}]}\nfixed: {disabled: A test.}", "does not allow other"},
		"another resource that is safe":   {off + ", interface: [{ref: routeros_x.a.name, is: safe-a}, {ref: routeros_x.b.name, is: safe-b}]}\nfixed: {disabled: A test.}", ""},
		"a ref that is a literal":         {off + ", interface: [{ref: '\"other\"', is: safe-a}, safe-b]}\nfixed: {disabled: A test.}", "is no attribute of another resource"},
		"a ref with a dot in a literal":   {off + ", interface: [{ref: '\"other.a\"', is: safe-a}, safe-b]}\nfixed: {disabled: A test.}", "is no attribute of another resource"},
		"a ref with more around it":       {off + ", interface: [{ref: 'replace(routeros_x.a.name, \"a\", \"b\")', is: safe-a}, safe-b]}\nfixed: {disabled: A test.}", "careful takes a ref only to an attribute"},
		"a lookup":                        {off + ", interface: [{lookup: find, offline: safe-a}, {lookup: find, offline: safe-b}]}\nfixed: {disabled: A test.}", "careful takes no lookup"},
	} {
		t.Run(name, func(t *testing.T) {
			f, own := measuredAlert(t)
			own.Setup.Set = nil
			own.Careful = map[string]ownCareful{"interface": {Only: []string{"safe-a", "safe-b"}, Disabled: []string{"ether1"}, Why: "It cuts the connection."}}
			own.Test = ownTest{}
			if err := yaml.Unmarshal([]byte(tt.test), &own.Test); err != nil {
				t.Fatal(err)
			}
			g, err := f.generate(own)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.testData(g)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("want %q, got %v", tt.want, err)
			}
		})
	}
}

// The risky fields of a menu that is there already reach no test and no table.
func TestRiskyInTests(t *testing.T) {
	f := testFacts(t)
	menu := "/system/routerboard/settings"
	info, ok := f.info(menu)
	if !ok {
		t.Fatal("no dump has it")
	}
	own := &ownPart{Resource: "routeros_system_routerboard_settings", Menu: menu, Existing: true, Attributes: map[string]ownAttribute{}}
	g := &generated{own: own, info: info}
	for _, arg := range []string{"boot-device", "boot-os", "force-backup-booter", "protected-routerboot", "reformat-hold-button"} {
		own.Attributes[snake(arg)] = ownAttribute{Description: "A test."}
		a, _ := f.argument(own, info, snake(arg), arg, "", false)
		if a == nil {
			t.Fatal(arg)
		}
		g.attributes = append(g.attributes, *a)
	}
	b, err := f.testData(g)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"force_backup_booter":  {false, false}`, `"protected_routerboot": {"disabled", "disabled"}`,
		`"No value is safe: the router does not start RouterOS any more."`, `"No value is safe: it erases the router."`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
	for _, a := range g.attributes {
		line, err := f.clearLine(own, a)
		want := map[string]string{"force_backup_booter": "force-backup-booter=no", "protected_routerboot": "protected-routerboot=disabled"}[a.name]
		if line != want || err != nil {
			t.Errorf("%s: want %q, got %q %v", a.name, want, line, err)
		}
	}
	filter := &ownPart{Resource: "routeros_x", Menu: "/ip/firewall/filter", Setup: ownSetup{Set: map[string]string{"chain": "input", "action": "drop"}},
		Careful: map[string]ownCareful{"chain": {Only: []string{"own"}, Why: "A test."}}}
	if _, err := f.sampleItem(filter, menuInfo{Commands: []string{"add"}}); err == nil || !strings.Contains(err.Error(), "does not allow chain=input") {
		t.Errorf("an item that is not safe: %v", err)
	}

	// An item that is not safe while it is enabled is disabled in every step.
	rule := &ownPart{Resource: "routeros_routing_rule", Menu: "/routing/rule", Existing: true}
	disabled, err := f.argument(rule, menuInfo{Commands: []string{"add", "set"}}, "disabled", "disabled", "", false)
	if err != nil || disabled.values != [2]string{"true", "true"} || !disabled.fixed {
		t.Errorf("%+v %v", disabled, err)
	}
	if err := rule.safeSteps("a", stepValues{"action": {`"drop"`}}); err == nil || !strings.Contains(err.Error(), "nothing disables it") {
		t.Errorf("%v", err)
	}
	testEveryInterface(t, f)
}

// An item that a step has enabled never takes in every interface: neither from the
// syntax, where all and dynamic are the only words, nor from a person.
func testEveryInterface(t *testing.T, f *facts) {
	for menu, arg := range map[string]string{"/ip/vrf": "interfaces", "/interface/dot1x/server": "interface"} {
		own := &ownPart{Resource: "routeros_x", Menu: menu, Existing: true, Attributes: map[string]ownAttribute{arg: {Description: "A test."}}}
		info, ok := f.info(menu)
		if !ok {
			t.Fatal(menu)
		}
		a, _ := f.argument(own, info, arg, arg, "", true)
		if a == nil || a.values != [2]string{} {
			t.Fatalf("%s: values that are not safe: %+v", menu, a)
		}
		g := &generated{own: own, info: info, attributes: []genAttribute{*a}}
		if _, err := f.testData(g); err == nil || !strings.Contains(err.Error(), "gap: test.values: two values for "+arg) {
			t.Errorf("%s: no gap: %v", menu, err)
		}
		for name, tt := range map[string]struct {
			steps stepValues
			ok    bool
		}{
			"enabled":                 {stepValues{arg: {`"lifecycle"`, `"all"`}}, false},
			"in a list":               {stepValues{arg: {`[]string{"lifecycle", "dynamic"}`}}, false},
			"all but one":             {stepValues{arg: {`"!lifecycle"`}}, false},
			"an object with the name": {stepValues{arg: {`ref{"[routeros_interface_list.a.name]", "all"}`}}, false},
			"from the router":         {stepValues{arg: {`lookup{offline: "ether2"}`}}, false},
			"enabled in one step":     {stepValues{arg: {`"all"`}, "disabled": {"true", "false"}}, false},
			"disabled in every step":  {stepValues{arg: {`"all"`}, "disabled": {"true", "true"}}, true},
			"another interface":       {stepValues{arg: {`"lifecycle"`, `ref{"routeros_interface_bridge.a.name", "lifecycle-a"}`}}, true},
			"another argument":        {stepValues{"protocol": {`"all"`}}, true},
		} {
			if err := own.safeSteps("a", tt.steps); (err == nil) != tt.ok {
				t.Errorf("%s, %s: %v", menu, name, err)
			}
		}
	}
	renamed := &ownPart{Resource: "routeros_x", Menu: "/ip/vrf", Rename: map[string]string{"ports": "interfaces"}}
	if err := renamed.safeSteps("a", stepValues{"ports": {`"all"`}}); err == nil {
		t.Error("another name hides that it is about interfaces")
	}
	item := &ownPart{Resource: "routeros_x", Menu: "/ppp/profile", Setup: ownSetup{Set: map[string]string{"name": "x", "interface-list": "all"}}}
	if _, err := f.sampleItem(item, menuInfo{Commands: []string{"add"}}); err == nil || !strings.Contains(err.Error(), "another value of interface-list") {
		t.Error("an item of the tests takes in every interface")
	}
	lists := genAttribute{name: "interface_list", arg: "interface-list", clear: clearRule{value: "all"}}
	if line, err := f.clearLine(item, lists); err == nil || !strings.Contains(err.Error(), "another value than all") {
		t.Errorf("a table for the tests has every interface: %q %v", line, err)
	}
}

// The probe adds items for a value that has to exist. The test of what clears the field
// has only those of the own part.
func TestClearLineProbeItem(t *testing.T) {
	f := testFacts(t)
	pool := genAttribute{name: "next_pool", arg: "next-pool", clear: clearRule{way: "none", measured: true, value: "t012-extra1"}}
	own := &ownPart{Resource: "routeros_x", Menu: "/ip/pool"}
	if line, err := f.clearLine(own, pool); err == nil || !strings.Contains(err.Error(), "is an item of the probe") {
		t.Errorf("a pool that the test does not have: %q %v", line, err)
	}
	own.Setup.Other = map[string]string{"next-pool": "lifecycle-a"}
	if line, err := f.clearLine(own, pool); line != "next-pool=lifecycle-a" || err != nil {
		t.Errorf("the pool of the setup: %q %v", line, err)
	}
}

// A word of removal that says nothing is an error, not a value for the router.
func TestCheckRemoval(t *testing.T) {
	f := testFacts(t)
	for name, tt := range map[string]struct{ menu, arg, way, want string }{
		"a word":                   {"/radius", "secret", "empty", ""},
		"a typo":                   {"/radius", "secret", "emtpy", "no such word"},
		"a typo of keep":           {"/radius", "protocol", "kepe", "no such word"},
		"a value of the syntax":    {"/radius", "protocol", "udp", ""},
		"yes or no":                {"/radius", "disabled", "no", ""},
		"another word there":       {"/radius", "disabled", "off", "no such word"},
		"a number":                 {"/radius", "accounting-port", "1813", ""},
		"out of the range":         {"/radius", "accounting-port", "70000", "no such word"},
		"a time":                   {"/radius", "timeout", "300ms", ""},
		"written out":              {"/radius", "secret", "value emtpy", ""},
		"written out, a word":      {"/radius", "secret", "value empty", "only empty"},
		"written out, and offered": {"/radius", "protocol", "value udp", "only udp"},
		"nothing":                  {"/radius", "secret", "value ", "a value is missing"},
	} {
		err := f.checkRemoval(tt.menu, tt.arg, tt.way)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: want %q, got %v", name, tt.want, err)
		}
	}
	if w := f.removalWord("/radius", "secret", "x"); w != "value x" {
		t.Error(w)
	}
	if !slices.IsSorted(removalWords) {
		t.Error("removalWords")
	}
}

// An own part that cannot be read says what is wrong with it.
func TestReadOwnPart(t *testing.T) {
	const head = "resource: routeros_x\nmenu: /x\n"
	for name, tt := range map[string]struct{ text, want string }{
		"good":        {head, ""},
		"empty":       {"", "the file is empty"},
		"a comment":   {"# nothing\n", "the file is empty"},
		"no resource": {"menu: /x\n", "resource: the name of it"},
		"no menu":     {"resource: routeros_x\n", "menu: the menu of routeros_x"},
		"two lines":   {head + "docs: |\n  https://example.com/a\n  https://example.com/b\n", "docs: one line"},
	} {
		_, err := readOwnPart("x.yaml", []byte(tt.text))
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: want %q, got %v", name, tt.want, err)
		}
	}
	dir := t.TempDir()
	for _, file := range []string{"a.yaml", "b.yml", "README.md"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(head), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := ownPartFiles(dir)
	if len(files) != 1 || err == nil || !strings.Contains(err.Error(), "b.yml: an own part is a file <resource>.yaml") {
		t.Errorf("%v %v", files, err)
	}
	if _, err := loadProbeParts(dir); err == nil {
		t.Error("the probe leaves out an own part")
	}
	if _, err := ownPartFiles(filepath.Join(dir, "none")); err != nil {
		t.Error(err)
	}
}

// The steps that skip can name are those of the common test.
func TestLifecycleSteps(t *testing.T) {
	b, err := os.ReadFile("../../routeros/provider_lifecycle_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for _, m := range regexp.MustCompile(`(?m)^\tstep\w+\s+lifecycleStep = "([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
		steps = append(steps, m[1])
	}
	if !slices.Equal(steps, lifecycleSteps) {
		t.Errorf("the common test has the steps %q, and the generator %q", steps, lifecycleSteps)
	}
}

// The exceptions without a reason, and steps that are not there.
func TestOwnTestReasons(t *testing.T) {
	for text, want := range map[string]string{
		"skip: {drfit: A test.}":                      "no step \"drfit\"",
		"skip: {drift: ''}":                           "no reason for drift",
		"before: [{func: f}]":                         "test.before: entry 1",
		"after: [{why: A test., func: 'f()'}]":        "test.after: entry 1",
		"before_import: [{values: {comment: a}}]":     "no reason for step 1",
		"before_import: [{why: A test.}]":             "step 1 has neither",
		"before_import: [{why: A test., check: f}]":   "",
		"skip: {drift: A test.}":                      "",
		"before: [{why: A test., func: testNothing}]": "",
	} {
		f, own := measuredAlert(t)
		if err := yaml.Unmarshal([]byte(text), &own.Test); err != nil {
			t.Fatal(err)
		}
		g, err := f.generate(own)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.testData(g)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: want %q, got %v", text, want, err)
		}
	}
}

// A probe that is stopped keeps the menus that are done, and the old lines of the
// others.
func TestProbeWritesEachMenu(t *testing.T) {
	dir := t.TempDir()
	files := probeFiles{filepath.Join(dir, "lists", "1.txt"), filepath.Join(dir, "added", "1.txt"), filepath.Join(dir, "cleared", "1.txt"), filepath.Join(dir, "addresses", "1.txt"), filepath.Join(dir, "reads", "1.txt")}
	of := func(keys ...string) probeResults {
		r := newProbeResults()
		for _, key := range keys {
			menu, _, _ := strings.Cut(key, " ")
			r.args[key], r.menus[menu] = argBehavior{Obs: obsList}, menuFresh{Added: true}
			r.cleared[key] = clearBehavior{Obs: clearUnknown, Why: "a test"}
		}
		return r
	}
	if err := files.write("1", of("/a x", "/a y", "/b x", "/c x")); err != nil {
		t.Fatal(err)
	}
	wanted := func(path string) bool { return path != "/c" }
	res, err := files.kept(wanted, false)
	if err != nil {
		t.Fatal(err)
	}
	old, err := files.kept(func(string) bool { return false }, false)
	if err != nil {
		t.Fatal(err)
	}
	res.add(of("/a z"))
	old.drop("/a")
	if err := files.write("1", res.over(old)); err != nil {
		t.Fatal(err)
	}
	got, err := files.kept(func(string) bool { return false }, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/a z", "/b x", "/c x"}
	if a, c := slices.Sorted(maps.Keys(got.args)), slices.Sorted(maps.Keys(got.cleared)); !slices.Equal(a, want) || !slices.Equal(c, want) || len(got.menus) != 3 {
		t.Errorf("want %v, got %v, %v and %d menus", want, a, c, len(got.menus))
	}
}

// What RouterOS takes only in one write with another argument has it in the line, unless the item could not have that one.
func TestClearLineNextTo(t *testing.T) {
	f := testFacts(t)
	own := &ownPart{Resource: "routeros_x", Menu: "/interface/vxlan", Test: ownTest{NextTo: map[string]map[string]string{"group": {"interface": "a b", "ttl": "5"}}}}
	a := genAttribute{name: "group", arg: "group", clear: clearRule{value: "239.0.0.2"}}
	if line, err := f.clearLine(own, a); line != "group=239.0.0.2 interface=a%20b ttl=5" || err != nil {
		t.Errorf("got %q %v", line, err)
	}
	own.Careful = map[string]ownCareful{"interface": {Only: []string{"c"}, Why: "A test."}}
	if line, err := f.clearLine(own, a); err == nil || !strings.Contains(err.Error(), "careful does not allow interface=a b") {
		t.Errorf("not safe: got %q %v", line, err)
	}
}
