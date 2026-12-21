package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The generated acceptance tests follow the probe files: a changed file
// (a new release, another order) needs go run ./tools/schema_changes
// -list-tests.
func TestListTestsUpToDate(t *testing.T) {
	if err := os.Chdir("../.."); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir("tools/schema_changes")
	probes, err := loadProbeDumps(listsDir, addedDir)
	if err != nil {
		t.Fatal(err)
	}
	want, err := listTestsSource(probes)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(listTestsFile)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is not what the probe files give (%v): go run ./tools/schema_changes -list-tests", listTestsFile, err)
	}
}

func TestWriteListTest(t *testing.T) {
	base := listCase{listTest: listTest{"routeros_x", "a", `name = "n"`}, path: "/x", arg: "a",
		values: []string{"v1", "v2"}, read: []string{"v1/32", "v2/32"}, order: "kept"}
	for _, tt := range []struct {
		set       bool
		dup       string
		want, not []string
	}{
		// The state holds what RouterOS reads back, as the router does.
		{false, "kept", []string{`"a.1", "v2/32"`, `[]string{"v2/32", "v1/32"}, true`, `[]string{"v1/32", "v1/32"}, true`},
			[]string{"ExpectError", "ExpectNonEmptyPlan"}},
		{false, "refused", []string{"ExpectError: regexp.MustCompile(`failure:\\s+v1\\s+already\\s+\\(in\\s+use\\)`)"},
			[]string{"ExpectNonEmptyPlan", "MustCompile(`.`)"}},
		{false, "dropped", []string{"ExpectNonEmptyPlan: true"}, []string{"ExpectError"}},
		{true, "dropped", []string{`TestCheckTypeSetElemAttr("routeros_x.test", "a.*", "v1/32")`,
			`[]string{"v1/32", "v2/32"}, false`, `"a.#", "1"`}, []string{"ExpectError", "ExpectNonEmptyPlan", `"a.0"`}},
	} {
		c := base
		c.set, c.dup = tt.set, tt.dup
		if tt.dup == "refused" {
			c.dupErr = "failure: v1 already (in use)"
		}
		var b bytes.Buffer
		writeListTest(&b, c)
		s := b.String()
		for _, w := range tt.want {
			if !strings.Contains(s, w) {
				t.Errorf("set=%v dup=%s: no %s in\n%s", tt.set, tt.dup, w, s)
			}
		}
		for _, n := range tt.not {
			if strings.Contains(s, n) {
				t.Errorf("set=%v dup=%s: %s in\n%s", tt.set, tt.dup, n, s)
			}
		}
		if strings.Count(s, "PlanOnly: true") < 2 {
			t.Errorf("set=%v dup=%s: no plan after each apply", tt.set, tt.dup)
		}
	}
}

// Releases that disagree get no test: it runs on all of them.
func TestListCaseOfDisagree(t *testing.T) {
	probes := map[string]probeDump{
		"7.24.8":  {Args: map[string]argBehavior{"/ip/pool ranges": {Obs: obsList, Order: "kept", Dup: "refused", DupErr: "failure: x", Values: []string{"a", "b"}}}},
		"7.26rc2": {Args: map[string]argBehavior{"/ip/pool ranges": {Obs: obsList, Order: "sorted", Dup: "refused", DupErr: "failure: x", Values: []string{"a", "b"}}}},
	}
	if _, err := listCaseOf(listTest{"routeros_ip_pool", "ranges", ""}, probes); err == nil {
		t.Error("releases that disagree gave a test")
	}
	delete(probes, "7.26rc2")
	if c, err := listCaseOf(listTest{"routeros_ip_pool", "ranges", ""}, probes); err != nil || c.order != "kept" {
		t.Errorf("%+v %v", c, err)
	}
	if _, err := listCaseOf(listTest{"routeros_ip_pool", "name", ""}, probes); err == nil {
		t.Error("a string attribute gave a list test")
	}
}

// A TypeList is tested only where RouterOS keeps the order given and the
// probe files say what it does with a duplicate; a set in any case.
func TestListCaseOfRefuses(t *testing.T) {
	one := func(path string, b argBehavior) map[string]probeDump {
		b.Obs, b.Values = obsList, []string{"a", "b"}
		return map[string]probeDump{"7.25.3": {Args: map[string]argBehavior{path: b}}}
	}
	pool := listTest{"routeros_ip_pool", "ranges", ""}
	for _, tt := range []struct {
		b    argBehavior
		want string
	}{
		{argBehavior{Order: "sorted", Dup: "kept"}, "does not keep in the order given (order sorted)"},
		{argBehavior{Order: "refused", Dup: "dropped"}, "(order refused)"},
		{argBehavior{Order: "other", Dup: "kept"}, "(order other)"},
		{argBehavior{Order: "kept", Dup: "other"}, "duplicates other"},
		{argBehavior{Order: "kept", Dup: "refused"}, "lack its answer"},
	} {
		if _, err := listCaseOf(pool, one("/ip/pool ranges", tt.b)); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%+v: got %v, want %q", tt.b, err, tt.want)
		}
	}
	for _, b := range []argBehavior{{Order: "kept", Dup: "dropped"}, {Order: "kept", Dup: "refused", DupErr: "failure: x"}} {
		if _, err := listCaseOf(pool, one("/ip/pool ranges", b)); err != nil {
			t.Errorf("%+v: %v", b, err)
		}
	}
	// A set: sorted and duplicates dropped are fine.
	if _, err := listCaseOf(listTest{"routeros_ip_ipsec_proposal", "enc_algorithms", ""},
		one("/ip/ipsec/proposal enc-algorithms", argBehavior{Order: "sorted", Dup: "other"})); err != nil {
		t.Errorf("set: %v", err)
	}
}

func TestErrorPattern(t *testing.T) {
	re := regexp.MustCompile(errorPattern("failure: range 1.2.3.4-5 (dup)"))
	for _, s := range []string{"Error: failure: range 1.2.3.4-5 (dup)", "failure: range\n  1.2.3.4-5 (dup)"} {
		if !re.MatchString(s) {
			t.Errorf("%q does not match %s", s, re)
		}
	}
	if re.MatchString("failure: range 1x2.3.4-5 (dup)") {
		t.Error("a dot matched any character")
	}
}
