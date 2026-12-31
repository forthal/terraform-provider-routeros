package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestMplsChecks(t *testing.T) {
	for _, c := range []struct {
		name           string
		check          func(interface{}, string) ([]string, []error)
		taken, refused []string
	}{
		{"labels", validateLabelRange, []string{"16-1048575", "1000-2023", "10000-1048575"},
			[]string{"", "5000", "1000-2022", "2999-1000", "15-1048575", "16-1048576", "0x10-1048575", "016-1048575", "16-1048575-", "a-b"}},
		{"bandwidth", validateBandwidthRange, []string{"1000000-2000000", "1-18446744073709551615", "5-5", "1000000"},
			[]string{"", "0", "5-", "-5", "1M", "1M-2M", "0-5", "2-1", "1-18446744073709551616", "-1-5", "+1-5"}},
		{"percent", validatePercent, []string{"0", "75", "100"}, []string{"", "101", "-1", "010", "0x10", "10%", "a"}},
		{"hops", validateHop, []string{"192.0.2.1/strict", "2001:DB8:0::1/loose"},
			[]string{"", "192.0.2.1", "192.0.2.1/32", "192.0.2.1/", "192.0.2.1/str", "x/strict", "fe80::1%ether1/strict", "192.0.2.1/strict/loose"}},
		{"route distinguisher", validateRouteDistinguisher,
			[]string{"65001:1", "0:0", "65001:4294967295", "192.0.2.1:2", "4200000000:1", "65536:65535", "65001L:1"},
			[]string{"", "x", "65001", "L:1", "65001:", ":1", "65001L:65536", "192.0.2.1L:1", "65536:65536", "192.0.2.1:65536", "rt:65001:1", "1:2:3", "2001:db8::1:1", "065001:1", "65001:01", "65001:1,65001:2"}},
		{"Cisco", validateCiscoVplsId, []string{"192.0.2.1&65001:3", "192.0.2.1&192.0.2.2:3"},
			[]string{"", "192.0.2.1", "65001:3", "192.0.2.1&", "&65001:3", "2001:db8::1&65001:3", "192.0.2.1&65001"}},
		{"peer", validateVplsPeer, []string{"192.0.2.1", "2001:DB8:0::1", "192.0.2.1@vrf1", "2001:db8::1@main"},
			[]string{"", "x", "192.0.2.1/32", "192.0.2.1%ether1", "fe80::1%ether1", "192.0.2.1@", "@vrf1"}},
	} {
		for _, v := range c.taken {
			if _, errs := c.check(v, "a"); len(errs) > 0 {
				t.Errorf("%s: %q: %v", c.name, v, errs)
			}
		}
		for _, v := range c.refused {
			if _, errs := c.check(v, "a"); len(errs) == 0 {
				t.Errorf("%s: takes %q", c.name, v)
			}
		}
	}
}

func TestMplsComparisons(t *testing.T) {
	for _, c := range []struct {
		name     string
		equal    schema.SchemaDiffSuppressFunc
		old, new string
		same     bool
	}{
		{"class", resourceClassEqual, "0xA", "10", true}, {"class", resourceClassEqual, "0xA", "0xa", true},
		{"class", resourceClassEqual, "0x10", "10", false}, {"class", resourceClassEqual, "0", "", false},
		{"class", resourceClassEqual, "0xA", "", false}, {"class", resourceClassEqual, "", "0", false},
		{"address", addressInVrfEqual, "2001:db8::1@vrf1", "2001:DB8:0::1@vrf1", true},
		{"address", addressInVrfEqual, "2001:db8::1", "2001:DB8:0::1", true},
		{"address", addressInVrfEqual, "fe80::1%ether1@vrf1", "FE80:0::1%ether1@vrf1", true},
		{"address", addressInVrfEqual, "192.0.2.1@main", "192.0.2.1", false},
		{"address", addressInVrfEqual, "192.0.2.1", "192.0.2.1@", false},
		{"address", addressInVrfEqual, "192.0.2.1@vrf1", "192.0.2.1@vrf2", false},
		{"address", addressInVrfEqual, "fe80::1%ether1", "fe80::1%ether2", false}, {"address", addressInVrfEqual, "192.0.2.1", "", false},
	} {
		if got := c.equal("", c.old, c.new, nil); got != c.same {
			t.Errorf("%s: %q and %q: %v, want %v", c.name, c.old, c.new, got, c.same)
		}
	}
}
