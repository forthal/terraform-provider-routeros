package routeros

import "testing"

func TestWifiDistance(t *testing.T) {
	for v, want := range map[string]bool{
		"": true, "0": true, "1": true, "2.5": true, "2.500": true, "0.001": true, "4294967.295": true,
		"4294967.296": false, "2.5001": false, "-1": false, "2,5": false, "2.": false, ".5": false, "1e3": false, "3km": false,
		"dynamic": false, "+1": false, " 1": false, "99999999999999999999": false,
	} {
		if _, errs := validateWifiDistance(v, "distance"); (errs == nil) != want {
			t.Errorf("%q: got %v, want it to be valid: %v", v, errs, want)
		}
	}
	for _, tt := range []struct {
		old, new string
		want     bool
	}{
		{"2.5", "2.500", true}, {"3", "3.0", true}, {"2.5", "2.501", false}, {"3", "", false}, {"", "3", false}, {"0", "", false},
	} {
		if got := wifiDistanceEqual("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("%q and %q: got %v", tt.old, tt.new, got)
		}
	}
}

func TestWifiTimes(t *testing.T) {
	for v, want := range map[string]bool{
		"": true, "90": true, "1h": true, "1h..2h": true, "01:00:00..01:30:00": true, "3600..7200": true,
		"1h..": false, "..2h": false, "..": false, "1h-2h": false, "1h..2h..3h": false, "never": false,
	} {
		if _, errs := validateWifiTimes(v, "channel_reselect_time"); (errs == nil) != want {
			t.Errorf("%q: got %v, want it to be valid: %v", v, errs, want)
		}
	}
	for _, tt := range []struct {
		old, new string
		want     bool
	}{
		{"1h..2h", "3600..7200", true}, {"01:00:00..01:30:00", "01:00..01:30", true}, {"1m30s", "90", true},
		{"1h..2h", "1h", false}, {"1h", "1h..2h", false}, {"1h..2h", "1h..3h", false}, {"1h", "", false}, {"", "0", false}, {"", "", true},
	} {
		if got := wifiTimesEqual("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("%q and %q: got %v", tt.old, tt.new, got)
		}
	}
}

func TestWifiValues(t *testing.T) {
	for v, want := range map[string]bool{"": true, "0": true, "0/1": true, "10/20": true, "0/": false, "/1": false, "0/1/2": false, "a": false} {
		if _, errs := validateWifiConnectPriority(v, "security_connect_priority"); (errs == nil) != want {
			t.Errorf("priority %q: got %v, want it to be valid: %v", v, errs, want)
		}
	}
	for v, want := range map[string]bool{
		"dns-redirection": true, "https-redirection:https://example.com/a": true, "terms-and-conditions": true, "terms": false, "https://example.com": false,
	} {
		if _, errs := validateWifiAccessType(v, "interworking_authentication_types"); (errs == nil) != want {
			t.Errorf("type %q: got %v, want it to be valid: %v", v, errs, want)
		}
	}
}

func TestWifiZeroAsWord(t *testing.T) {
	equal := wifiTimeOrWordEqual("disabled")
	for _, tt := range []struct {
		old, new string
		want     bool
	}{
		{"disabled", "0", true}, {"0s", "disabled", true}, {"disabled", "disabled", true}, {"1m30s", "90", true},
		{"disabled", "", false}, {"", "disabled", false}, {"", "0", false}, {"disabled", "1m", false}, {"1m", "unlimited", false},
		{"unlimited", "unlimited", true},
	} {
		if got := equal("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("%q and %q: got %v", tt.old, tt.new, got)
		}
	}
	for v, want := range map[string]string{"0": "disabled", "disabled": "disabled", "5530": "5530", "": ""} {
		if got := wifiNoFrequency(v); got != want {
			t.Errorf("%q: got %q, want %q", v, got, want)
		}
	}
}

func TestWifiHexadecimal(t *testing.T) {
	for _, tt := range []struct {
		old, new string
		want     bool
	}{{"010A", "010a", true}, {"010A", "010B", false}, {"010A", "", false}, {"", "010a", false}} {
		if got := wifiHexadecimalEqual("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("%q and %q: got %v", tt.old, tt.new, got)
		}
	}
}
