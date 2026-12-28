package routeros

import "testing"

func TestValidateMulticast(t *testing.T) {
	for v, ok := range map[string]bool{
		"239.192.0.1": true, "224.0.0.1": true, "ff05::1:3": true, "FF05::1": true,
		"192.0.2.1": false, "2001:db8::1": false, "239.192.0.0/24": false, "ff02::1%ether1": false, "": false, "group": false,
	} {
		if _, errs := validateMulticast(v, "groups"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}
