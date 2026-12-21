package main

import (
	"bytes"
	"os"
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
		{false, "kept", []string{`"a.1", "v2"`, `[]string{"v2/32", "v1/32"}, true`, `[]string{"v1/32", "v1/32"}, true`},
			[]string{"ExpectError", "ExpectNonEmptyPlan"}},
		{false, "refused", []string{"ExpectError"}, []string{"ExpectNonEmptyPlan"}},
		{false, "dropped", []string{"ExpectNonEmptyPlan: true"}, []string{"ExpectError"}},
		{true, "dropped", []string{`TestCheckTypeSetElemAttr("routeros_x.test", "a.*", "v1")`,
			`[]string{"v1/32", "v2/32"}, false`, `"a.#", "1"`}, []string{"ExpectError", "ExpectNonEmptyPlan", `"a.0"`}},
	} {
		c := base
		c.set, c.dup = tt.set, tt.dup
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
		"7.24.8":  {Args: map[string]argBehavior{"/ip/pool ranges": {Obs: obsList, Order: "kept", Dup: "refused", Values: []string{"a", "b"}}}},
		"7.26rc2": {Args: map[string]argBehavior{"/ip/pool ranges": {Obs: obsList, Order: "sorted", Dup: "refused", Values: []string{"a", "b"}}}},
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
