package main

import (
	"maps"
	"testing"
)

// Long-term has the menu of the IGMP templates without an add, so an item is there only since the next release.
func TestMenuSince(t *testing.T) {
	f := testFacts(t)
	for menu, want := range map[string]string{
		"/routing/pimsm/igmp-interface-template": "7.25", "/interface/xfrm": "7.25", "/routing/pimsm/interface-template": "", "/ip/upnp": "",
	} {
		if got := f.menuSince(menu); got != want {
			t.Errorf("%s: since %q, want %q", menu, got, want)
		}
	}
}

// A device with an argument does not take away the release that the other dumps say.
func TestArgumentsSince(t *testing.T) {
	const menu = "/a"
	dump := func(args ...string) syntaxDump {
		d := syntaxDump{}
		for _, arg := range args {
			d[menu+" "+arg] = argSyntax{}
		}
		return d
	}
	f := &facts{syntax: map[string]syntaxDump{
		"7.24.8": dump("old"), "7.25.3": dump("old", "new"), "7.26rc2": dump("old", "new", "newer", "late"),
		"7.25.3-arm64": dump("old", "new", "newer", "device"),
	}}
	want := map[string]string{"old": "", "new": "7.25", "newer": "", "late": "7.26", "device": ""}
	if got := f.arguments(menu); !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
