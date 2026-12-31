package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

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
	for v, want := range map[string]bool{"": true, "0": true, "0/1": true, "10/20": true, "0/": false, "/1": false, "0/1/2": false, "a": false,
		"4294967295": true, "4294967296": false, "0/4294967295": true, "0/4294967296": false, "-1": false, "+1": false, " 1": false} {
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

func TestWifiTimeLimits(t *testing.T) {
	r := Provider().ResourcesMap
	for _, tt := range []struct {
		resource, attribute string
		valid, refused      []string
	}{
		{"routeros_wifi_network", "beacon_interval", []string{"100ms", "0.1", "1s", "1", "1000ms", "00:00:01"},
			[]string{"99ms", "1001ms", "0", "2s", "100", "often", ""}},
		{"routeros_wifi_network", "security_group_key_update", []string{"30s", "30", "00:00:30", "1h", "7101w3d6h28m15s", "4294967295"},
			[]string{"29s", "0", "7101w3d6h28m16s", "never", ""}},
		{"routeros_wifi_network_radio", "channel_reselect_interval", []string{"1s", "42w6d", "1s..42w6d", "1h..2h", ""},
			[]string{"0", "42w6d1s", "0s..1h", "1h..43w", "1h..", "never"}},
	} {
		validate := r[tt.resource].Schema[tt.attribute].ValidateFunc
		for _, v := range tt.valid {
			if _, errs := validate(v, tt.attribute); errs != nil {
				t.Errorf("%s: %v", tt.resource, errs)
			}
		}
		for _, v := range tt.refused {
			if _, errs := validate(v, tt.attribute); errs == nil {
				t.Errorf("%s: %s takes %q", tt.resource, tt.attribute, v)
			}
		}
	}
}

// The generator writes text for lists of numbers, so the own parts set the type.
func TestWifiNumberLists(t *testing.T) {
	r := Provider().ResourcesMap
	for _, tt := range []struct {
		resource, attribute string
		list                schema.ValueType
	}{
		{"routeros_wifi_network", "interworking_operational_classes", schema.TypeList},
		{"routeros_wifi_network", "security_dh_groups", schema.TypeSet},
		{"routeros_wifi_network_radio", "configuration_chains", schema.TypeSet},
		{"routeros_wifi_network_radio", "configuration_tx_chains", schema.TypeSet},
	} {
		s := r[tt.resource].Schema[tt.attribute]
		if s.Type != tt.list {
			t.Errorf("%s: %s is a %v, want a %v", tt.resource, tt.attribute, s.Type, tt.list)
		}
		if elem, ok := s.Elem.(*schema.Schema); !ok || elem.Type != schema.TypeInt {
			t.Errorf("%s: %s does not have numbers: %#v", tt.resource, tt.attribute, s.Elem)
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

// Somebody cleared the only radio chain, which is 0, on the router: the plan has to show it.
func TestWifiChainZeroCleared(t *testing.T) {
	s := ResourceWifiNetworkRadio().Schema
	for _, chains := range [][]any{{0}, {0, 1}} {
		d := schema.TestResourceDataRaw(t, s, map[string]any{"configuration_chains": chains, "configuration_tx_chains": chains})
		if diags := clearUnsetFields(s, d, map[string]struct{}{"configuration_tx_chains": {}}); diags.HasError() {
			t.Fatal(diags)
		}
		if got := d.Get("configuration_chains").(*schema.Set).Len(); got != 0 {
			t.Errorf("%v, which the router does not have any more: %d left in the state", chains, got)
		}
		if got := d.Get("configuration_tx_chains").(*schema.Set).Len(); got != len(chains) {
			t.Errorf("%v, which the router has: %d in the state", chains, got)
		}
	}
}
