package main

import "testing"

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
