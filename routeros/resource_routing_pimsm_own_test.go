package routeros

import "testing"

func TestValidateMulticastRange(t *testing.T) {
	for v, ok := range map[string]bool{
		"239.192.0.1": true, "239.192.0.0/16": true, "224.0.0.0/4": true, "ff05::1": true, "FF05::/16": true, "ff00::/8": true,
		"": false, "192.0.2.1": false, "192.0.2.0/24": false, "224.0.0.0/3": false, "fe00::/7": false, "ff00::/7": false, "0.0.0.0/0": false,
		"239.192.0.1%lo": false, "group.example": false, "2001:db8::/32": false,
	} {
		if _, errs := validateMulticastRange(v, "group"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v, want it taken: %v", v, errs, ok)
		}
	}
}

func TestMulticastRangeEqual(t *testing.T) {
	for v, want := range map[[2]string]bool{
		{"ff05::/16", "FF05:0::/16"}: true, {"ff05::1", "FF05:0:0::1"}: true, {"239.192.0.0/16", "239.192.0.0/16"}: true,
		{"239.192.0.1", "239.192.0.1/32"}: false, {"239.192.0.0/16", "239.192.0.0/17"}: false, {"", "239.192.0.0/16"}: false, {"239.192.0.0/16", ""}: false,
	} {
		if got := multicastRangeEqual("", v[0], v[1], nil); got != want {
			t.Errorf("%v: %v, want %v", v, got, want)
		}
	}
}

func TestAddressOnInterface(t *testing.T) {
	for v, ok := range map[string]bool{
		"10.0.0.1%lo": true, "2001:db8::1%bridge": true, "fe80::1%vlan 10": true,
		"": false, "10.0.0.1": false, "10.0.0.1%": false, "%lo": false, "10.0.0.0/24%lo": false, "router.example%lo": false,
	} {
		if _, errs := validateAddressOnInterface(v, "address"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v, want it taken: %v", v, errs, ok)
		}
	}
	for v, want := range map[[2]string]bool{
		{"2001:db8::1%lo", "2001:DB8:0::1%lo"}: true, {"10.0.0.1%lo", "10.0.0.1%lo"}: true,
		{"10.0.0.1%lo", "10.0.0.1%bridge"}: false, {"10.0.0.1%lo", "10.0.0.2%lo"}: false, {"10.0.0.1%lo", ""}: false, {"", "10.0.0.1%lo"}: false,
	} {
		if got := addressOnInterfaceEqual("", v[0], v[1], nil); got != want {
			t.Errorf("%v: %v, want %v", v, got, want)
		}
	}
}
