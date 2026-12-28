package routeros

import "testing"

// What RouterOS takes and refuses, from tools/schema_changes/addresses.
func TestL2tpClients(t *testing.T) {
	for v, ok := range map[string]bool{
		"192.0.2.1": true, "192.0.2.1/32": true, "192.0.2.0/24": true, "0.0.0.0/0": true, "2001:db8::1": true, "2001:db8::77/64": true,
		"192.0.2.77/24": false, "192.0.2.0/255.255.255.0": false, "!192.0.2.1": false, "router.example": false, "": false,
	} {
		if _, errs := validateL2tpClients(v, "address"); (len(errs) == 0) != ok {
			t.Errorf("validateL2tpClients(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
}
