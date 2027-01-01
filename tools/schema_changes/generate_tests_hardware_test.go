package main

import (
	"strings"
	"testing"
)

// The tests run on virtual routers: what only a real one has is no part of them.
func TestOnlyOnHardware(t *testing.T) {
	f := &facts{args: map[string]map[string][]string{
		"7.24.8":        {"/a": {"old"}},
		"7.25.3":        {"/a": {"old", "new"}},
		"7.25.3-arm64":  {"/a": {"old", "new", "arm"}},
		"7.25.3-hapax3": {"/a": {"old", "new", "poe"}, "/led": {"type"}},
	}}
	for where, want := range map[[2]string]bool{
		{"/a", "old"}:    false,
		{"/a", "new"}:    false,
		{"/a", "arm"}:    false,
		{"/a", "poe"}:    true,
		{"/a", "none"}:   false, // No dump has it: absent says why.
		{"/led", "type"}: false, // The whole menu: needs.hardware says that.
	} {
		if got := f.onlyOnHardware(where[0], where[1]); got != want {
			t.Errorf("%v: %t, want %t", where, got, want)
		}
	}
}

// A value for such an argument is a gap, unless all tests of the resource need a real router.
func TestValueOnlyOnHardware(t *testing.T) {
	f := testFacts(t)
	f.args = map[string]map[string][]string{"7.25.3": {"/x": {"old"}}, "7.25.3-hapax3": {"/x": {"old", "poe"}}}
	for _, tt := range []struct{ arg, hardware, gap string }{
		{"old", "", ""},
		{"poe", "", "test.untested: poe: only a real router has it"},
		{"poe", "switch", ""},
	} {
		g := &generated{own: &ownPart{Resource: "routeros_x", Menu: "/x"}, attributes: []genAttribute{{name: tt.arg, arg: tt.arg,
			kind: "String", values: [2]string{`"a"`, `"b"`}, fields: []field{{"Optional", "true"}}}}}
		g.own.Needs.Hardware = tt.hardware
		_, _, err := f.testPlan(g)
		if (err == nil) != (tt.gap == "") || err != nil && !strings.Contains(err.Error(), tt.gap) {
			t.Errorf("%s with %q: %v", tt.arg, tt.hardware, err)
		}
	}
}
