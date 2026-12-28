package routeros

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// What the lists of the routing filters share: community lists and lists of numbers.

// reLeadingZero is a number with a zero in front. RouterOS reads 010 as octal, 8, and shows that.
var reLeadingZero = regexp.MustCompile(`(^|[^0-9A-Za-z.])0[0-9]`)

// validateCommunity takes a community as RouterOS shows it, or a plan would have the change again after each apply. What
// else is wrong with one RouterOS says.
func validateCommunity(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	switch {
	case v == "" || strings.ContainsAny(v, ", \t\n"):
		return nil, []error{fmt.Errorf("%s: %q is not one community: each has a value of its own in the set", k, v)}
	case v != strings.ToLower(v):
		return nil, []error{fmt.Errorf("%s: %q has capital letters: RouterOS takes %q", k, v, strings.ToLower(v))}
	case strings.HasPrefix(v, "0x"):
		number := "a decimal number"
		if n, err := strconv.ParseUint(v[2:], 16, 64); err == nil {
			number = strconv.FormatUint(n, 10)
		}
		return nil, []error{fmt.Errorf("%s: %q is hexadecimal, and RouterOS shows it as %s: write that", k, v, number)}
	case reLeadingZero.MatchString(v):
		return nil, []error{fmt.Errorf("%s: %q has a number with a 0 in front, which RouterOS reads as another number", k, v)}
	}
	return nil, nil
}

// validateExtCommunity takes an extended community: one number, or a type in full and its value. RouterOS takes numbers that
// have no place in a community, too: it shows 18446744073709551616 as 0, and rt:1:4294967296 and rt:1:-1 as they are.
func validateExtCommunity(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	kind, value, typed := strings.Cut(v, ":")
	if typed && kind == strings.ToLower(kind) && kind != "rt" && kind != "soo" {
		return nil, []error{fmt.Errorf("%s: %q has the type %q, and the types are rt and soo", k, v, kind)}
	}
	if _, errs := validateCommunity(i, k); len(errs) > 0 {
		return nil, errs
	}
	if !typed {
		if _, err := strconv.ParseUint(v, 10, 64); errors.Is(err, strconv.ErrRange) {
			return nil, []error{fmt.Errorf("%s: %q is more than a number of 64 bits, up to %d", k, v, uint64(math.MaxUint64))}
		}
		return nil, nil
	}
	of, number, _ := strings.Cut(value, ":")
	as, ok := listNumber(of)
	limit, why := uint64(math.MaxUint16), ", as an AS above 65535 or an address leaves no room for more"
	if ok && as <= math.MaxUint16 {
		limit, why = math.MaxUint32, ""
	}
	if address, err := netip.ParseAddr(of); !ok && (err != nil || !address.Is4()) {
		return nil, []error{fmt.Errorf("%s: %q needs the number of an AS or an IPv4 address after the type %s", k, v, kind)}
	}
	if n, ok := listNumber(number); !ok || n > limit {
		return nil, []error{fmt.Errorf("%s: %q must end with a number up to %d%s", k, v, limit, why)}
	}
	return nil, nil
}

// validateNumList takes a number or a range of them, as RouterOS shows it.
func validateNumList(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	from, to, isRange := strings.Cut(v, "-")
	first, ok := listNumber(from)
	last := first
	if isRange && ok {
		last, ok = listNumber(to)
	}
	switch {
	case !ok:
		return nil, []error{fmt.Errorf("%s: %q is not a number or a range of numbers, such as 100-1500, without a 0 in front", k, v)}
	case isRange && first >= last:
		return nil, []error{fmt.Errorf("%s: %q must end with a higher number than it starts with; a single number has no -", k, v)}
	}
	return nil, nil
}

func listNumber(s string) (uint64, bool) {
	n, err := strconv.ParseUint(s, 10, 32)
	return n, err == nil && strconv.FormatUint(n, 10) == s
}
