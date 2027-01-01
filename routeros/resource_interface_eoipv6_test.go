package routeros

import "testing"

func TestNumberOrWord(t *testing.T) {
	for v, ok := range map[string]bool{
		"inherit": true, "0": true, "63": true, "64": false, "-1": false, "010": false, "+1": false, "": false, "auto": false,
	} {
		if _, errs := validateNumberOrWord("inherit", 0, 63)(v, "dscp"); (len(errs) == 0) != ok {
			t.Errorf("validateNumberOrWord(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
	// More than an int of a 32-bit system.
	for v, ok := range map[string]bool{"none": true, "4294967295": true, "4294967296": false, "0": false} {
		if _, errs := validateNumberOrWord("none", 1, 4294967295)(v, "bandwidth"); (len(errs) == 0) != ok {
			t.Errorf("validateNumberOrWord(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
}
