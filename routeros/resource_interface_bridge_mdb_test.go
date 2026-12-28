package routeros

import "testing"

func TestMulticastGroup(t *testing.T) {
	for v, ok := range map[string]bool{
		"239.1.2.3": true, "ff15::1": true, "FF15:0:0::1": true, "01:00:5e:7f:00:0a": true, "01-00-5E-7F-00-0A": true,
		"192.0.2.1": false, "2001:db8::1": false, "02:00:00:00:00:01": false, "": false, "ff15::1/128": false, "group": false,
	} {
		if _, errs := validateMulticastGroup(v, "group"); (len(errs) == 0) != ok {
			t.Errorf("validateMulticastGroup(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
	for _, tt := range []struct {
		old, new string
		want     bool
	}{
		{"01:00:5E:7F:00:0A", "01-00-5e-7f-00-0a", true},
		{"ff15::1", "FF15:0:0:0:0:0:0:1", true},
		{"239.1.2.3", "239.1.2.3", true},
		{"239.1.2.3", "239.1.2.4", false},
		{"ff15::1", "ff15::2", false},
		{"01:00:5E:7F:00:0A", "01:00:5E:7F:00:0B", false},
		{"239.1.2.3", "::ffff:239.1.2.3", false},
		{"", "", false},
		{"", "ff15::1", false},
	} {
		if got := multicastGroupEqual("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("multicastGroupEqual(%q, %q) is %t", tt.old, tt.new, got)
		}
	}
}
