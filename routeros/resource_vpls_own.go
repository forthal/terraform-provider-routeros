package routeros

import (
	"fmt"
	"math"
	"net/netip"
	"strings"
)

// What the two kinds of VPLS share, and the numbers that they are known by.

// validateRouteDistinguisher takes a route distinguisher or a route target as RouterOS shows it: 65001:10, 192.0.2.1:10 or
// 65001L:10, where the L says that the number of the AS has four bytes. RouterOS refuses other text, and shows a number
// with a 0 in front as another one.
func validateRouteDistinguisher(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	as, number, _ := strings.Cut(v, ":")
	limit := uint64(math.MaxUint16)
	digits, long := strings.CutSuffix(as, "L")
	n, ok := listNumber(digits)
	if ok && !long && n <= math.MaxUint16 {
		limit = math.MaxUint32
	}
	if address, err := netip.ParseAddr(as); err == nil {
		ok = address.Is4()
	}
	if last, okLast := listNumber(number); !ok || !okLast || last > limit {
		return nil, []error{fmt.Errorf("%s: %q is not a number of an AS or an IPv4 address, and a number behind it, such as "+
			"65001:10 (up to 4294967295, or up to 65535 behind an address or an AS above 65535)", k, v)}
	}
	return nil, nil
}

// validateCiscoVplsId takes the address of a router and a route distinguisher: 192.0.2.1&65001:10.
func validateCiscoVplsId(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	router, number, _ := strings.Cut(v, "&")
	address, err := netip.ParseAddr(router)
	if _, errs := validateRouteDistinguisher(number, k); err != nil || !address.Is4() || len(errs) > 0 {
		return nil, []error{fmt.Errorf("%s: %q is not an IPv4 address and a route distinguisher, such as 192.0.2.1&65001:10", k, v)}
	}
	return nil, nil
}

// validateVplsPeer takes the address of the other router, and a VRF behind it.
func validateVplsPeer(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	address, _ := cutVrf(v)
	if a, err := netip.ParseAddr(address); err != nil || a.Zone() != "" || strings.HasSuffix(v, "@") {
		return nil, []error{fmt.Errorf("%s: %q is not an address such as 192.0.2.1 or 192.0.2.1@vrf1", k, v)}
	}
	return nil, nil
}
