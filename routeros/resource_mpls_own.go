package routeros

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// endsOfRange reads the two ends of 1000-1999, or a single number as both, as RouterOS shows them: without 0x, a 0 in front and 1M.
func endsOfRange(s string) (first, last uint64, ok bool) {
	from, to, two := strings.Cut(s, "-")
	if !two {
		to = from
	}
	number := func(s string) uint64 {
		n, err := strconv.ParseUint(s, 10, 64)
		ok = ok && err == nil && strconv.FormatUint(n, 10) == s
		return n
	}
	ok = true
	first, last = number(from), number(to)
	return first, last, ok
}

// validateLabelRange: RouterOS refuses fewer than 1024 labels, and the plan says so before the apply.
func validateLabelRange(i interface{}, k string) ([]string, []error) {
	const lowest, highest, least = 16, 1048575, 1024
	v, _ := i.(string)
	first, last, ok := endsOfRange(v)
	if !ok || first < lowest || last > highest || last < first || last-first+1 < least {
		return nil, []error{fmt.Errorf("%s: %q is not a range of at least %d labels between %d and %d, such as 10000-1048575",
			k, v, least, lowest, highest)}
	}
	return nil, nil
}

// validateBandwidthRange refuses 1M-2M, which RouterOS shows as 1000000-2000000, and 2000000-1000000, which it takes.
func validateBandwidthRange(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	first, last, ok := endsOfRange(v)
	if !ok || first == 0 || last < first {
		return nil, []error{fmt.Errorf("%s: %q is not a number of bits per second from 1, or the least and the most, such as 1000000-2000000", k, v)}
	}
	return nil, nil
}

// resourceClassEqual: RouterOS shows 10 as 0xA. HexEqual would hide that the attribute was removed.
func resourceClassEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, ok := parseWholeNumber(old)
	n, okNew := parseWholeNumber(new)
	return ok && okNew && o == n
}

// validatePercent takes 0 to 100 as RouterOS shows it: 010 comes back as 10.
func validatePercent(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if n, ok := listNumber(v); !ok || n > 100 {
		return nil, []error{fmt.Errorf("%s: %q is not a number from 0 to 100", k, v)}
	}
	return nil, nil
}

// hop reads a router on the way of a tunnel: 192.0.2.1/strict.
func hop(s string) (address netip.Addr, kind string, ok bool) {
	host, kind, _ := strings.Cut(s, "/")
	address, err := netip.ParseAddr(host)
	return address, kind, err == nil && address.Zone() == "" && (kind == "strict" || kind == "loose")
}

func validateHop(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if _, _, ok := hop(v); !ok {
		return nil, []error{fmt.Errorf("%s: %q is not an address with /strict or /loose, such as 10.0.12.1/strict", k, v)}
	}
	return nil, nil
}

// hopsEqual: RouterOS writes an IPv6 address in its short form.
var hopsEqual = ListEqual(func(s string) string {
	if address, kind, ok := hop(s); ok {
		return address.String() + "/" + kind
	}
	return s
})

// addressInVrfEqual compares 2001:db8::1@vrf1 however the address is written, also with an interface behind it. RouterOS
// keeps a VRF main that somebody wrote.
func addressInVrfEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, oldVrf := cutVrf(old)
	n, newVrf := cutVrf(new)
	return oldVrf == newVrf && strings.HasSuffix(old, "@") == strings.HasSuffix(new, "@") && ipTextEqual("", o, n, nil)
}

func validateBandwidthAverage(i interface{}, k string) ([]string, []error) {
	return nil, checkBandwidthInterval(i, k, time.Second)
}

func validateBandwidthUpdate(i interface{}, k string) ([]string, []error) {
	return nil, checkBandwidthInterval(i, k, time.Minute)
}

// checkBandwidthInterval takes the times of the automatic bandwidth of a tunnel. The longest one that RouterOS takes ends
// in milliseconds (7.24.8, 7.25.3 and 7.26rc4).
func checkBandwidthInterval(i interface{}, k string, least time.Duration) []error {
	const most = 42949672950 * time.Millisecond
	v, _ := i.(string)
	if d, err := ParseDuration(v, time.Second); err != nil || d < least || d > most {
		return []error{fmt.Errorf("%s: %q is not a time from %v to 71w2h27m52s950ms", k, v, least)}
	}
	return nil
}
