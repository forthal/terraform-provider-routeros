package routeros

import "testing"

func TestValidateDateTime(t *testing.T) {
	for v, ok := range map[string]bool{
		"2030-01-31 00:00:00": true, "2030-01-31 23:59:59": true,
		"": false, "0": false, "0s": false, "2030-01-31": false, "2030-02-30 00:00:00": false, "2030-1-31 00:00:00": false,
		"2030-01-31T00:00:00Z": false, "2030-01-31 00:00:00.5": false,
	} {
		if _, errs := validateDateTime(v, "valid_from"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}
