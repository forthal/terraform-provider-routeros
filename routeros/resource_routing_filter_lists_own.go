package routeros

import (
	"fmt"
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

// validateExtCommunity takes an extended community: one number, or a type in full and its value.
func validateExtCommunity(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if kind, _, typed := strings.Cut(v, ":"); typed && kind == strings.ToLower(kind) && kind != "rt" && kind != "soo" {
		return nil, []error{fmt.Errorf("%s: %q has the type %q, and the types are rt and soo", k, v, kind)}
	}
	return validateCommunity(i, k)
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
