package main

import "testing"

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
