package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The generator is a proposal (ADR-0007): the resources it writes are in
// testdata/generated, and routeros/ does not use them yet. These tests are the
// proof that it could. After a change of the generator or of an own part:
//
//	go test ./tools/schema_changes -run TestGenerate -update
var updateGenerated = flag.Bool("update", false, "write testdata/generated again")

const generatedDir = "testdata/generated"

// ownParts reads all of resources/.
func ownParts(t *testing.T, f *facts) []*generated {
	t.Helper()
	files, err := filepath.Glob("resources/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no own parts: %v", err)
	}
	var all []*generated
	for _, file := range files {
		g, err := f.fromFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if want := g.own.Resource + ".yaml"; filepath.Base(file) != want {
			t.Errorf("%s: it is of %s", file, g.own.Resource)
		}
		all = append(all, g)
	}
	return all
}

func testFacts(t *testing.T) *facts {
	t.Helper()
	f, err := loadFacts(".")
	if err != nil {
		t.Fatal(err)
	}
	return f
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
	for _, g := range ownParts(t, testFacts(t)) {
		name := "resource_" + strings.TrimPrefix(g.own.Resource, "routeros_")
		for file, write := range map[string]func() ([]byte, error){
			name + ".go": g.source, name + "_lifecycle_test.go": g.testData,
		} {
			b, err := write()
			if err != nil {
				t.Fatal(err)
			}
			golden(t, file, b)
		}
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
	entries := map[string]ownChange{} // by resource, attribute and field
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
		add := func(attribute string, own []ownChange) {
			for _, c := range own {
				entries[g.own.Resource+" "+attribute+" "+strings.Replace(c.Set, "ValidateFunc", "Validation", 1)] = c
			}
		}
		add("", g.own.Extra)
		for name, a := range g.own.Attributes {
			add(name, a.Own)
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
		c, ok := entries[key]
		if !ok {
			t.Errorf("a difference without an own entry: %s", d)
			continue
		}
		used[key] = true
		attribute := d.attribute
		if attribute == "" {
			attribute = "-"
		}
		fmt.Fprintf(&report, "%s | %s | %s | %s | %q | %q | %s\n", c.Kind, d.resource, attribute, d.field, d.byHand, d.generated, c.Why)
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
	files, err := overlayFiles(root, ownParts(t, testFacts(t)), true)
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range ownFiles(t, true) {
		files[filepath.Join(root, "routeros", "zz_"+name)] = src
	}
	tests := []string{"TestAccIpPoolTest_basic", "TestAccUPNPSettingsTest_basic", "TestAccRadiusTest_basic", "TestAccIpDhcpServerAlertTest_basic"}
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
		b, err := os.ReadFile(filepath.Join("resources", name+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, menu := range []string{"/queue/interface", "/ip/ssh/known-hosts"} { // no add, no set
		if _, err := f.generate(&ownPart{Resource: "routeros_test", Menu: menu}); err == nil || !strings.Contains(err.Error(), "standard has no") {
			t.Errorf("%s: want a gap in the standard, got %v", menu, err)
		}
	}
	alert, radius, pool := read("routeros_ip_dhcp_server_alert"), read("routeros_radius"), read("routeros_ip_pool")
	for _, tt := range []struct{ name, own, old, new, want string }{
		{"required", alert, "required: [interface]\n", "", "gap: required: which arguments add refuses"},
		{"required, and measured", radius, "replaced: {}\n", "replaced: {}\nrequired: [address]\n", "the probe has measured it (address)"},
		{"replaced", alert, "replaced: {}\n", "", "gap: replaced"},
		{"ordered", radius, "ordered: false # the provider has never had it\n", "", "gap: ordered"},
		{"ordered without move", alert, "secrets: {}\n", "secrets: {}\nordered: true\n", "gap: ordered"},
		{"secrets", alert, "secrets: {}\n", "", "gap: secrets"},
		{"removal", radius, "domain, realm", "realm", "gap: domain: removal"},
		{"removal in two ways", radius, "none: [certificate]", "none: [certificate, realm]", "gap: realm: removal: one of empty, none"},
		{"removal that a comparison hides", radius, "require_message_auth, timeout]", "require_message_auth]\n  empty2: [timeout]", "TimeEqual hides"},
		{"one or several", alert, "    list: false\n    description: The interface", "    description: The interface", "gap: interface: list"},
		{"order", pool, "    order: matters\n", "", "gap: ranges: order"},
		{"words", radius, "  protocol:\n    words: closed\n", "  protocol:\n", "gap: protocol: words"},
		{"read-only", radius, "    read_only: String\n", "", "gap: status is read-only"},
		{"counter", pool, "  used: A counter.\n", "", "gap: used is read-only"},
		{"description", radius, "    description: RADIUS calling station identifier.\n", "    words: open\n", "gap: called_id: no entry with a description"},
		{"a new argument in a release", radius, "  called_id:\n    description: RADIUS calling station identifier.\n", "", "gap: called_id: no entry with a description"},
		{"misspelled attribute", radius, "\n  called_id:\n", "\n  caled_id:\n", "no release has caled_id"},
		{"misspelled key", pool, "order: matters", "word: closed", "field word not found"},
		{"no reason", radius, `why: "The provider has none."`, `why: ""`, "an own entry needs kind"},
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
	b, err := os.ReadFile("resources/routeros_radius.yaml")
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
