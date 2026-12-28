package routeros

import "testing"

func TestValidateIsis(t *testing.T) {
	for v, want := range map[string][2]bool{ // an area, a system ID
		"49.0001": {true, false}, "49": {true, false}, "49.00AB": {true, false}, "0000.0000.00AB": {false, true}, "49.0001.00ab": {true, false}, "0000.0000.00ab": {false, true},
		"": {}, "49.1": {}, "49.0001.": {}, "x": {}, "0x49": {}, "0000.0000": {}, "0000.0000.0001.00": {}, "000000000001": {},
	} {
		_, area := validateIsisArea(v, "areas")
		_, id := validateIsisSystemId(v, "system_id")
		if got := [2]bool{len(area) == 0, len(id) == 0}; got != want {
			t.Errorf("%q: want %v, got %v (%v, %v)", v, want, got, area, id)
		}
	}
}
