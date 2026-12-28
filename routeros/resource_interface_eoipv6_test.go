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
}
