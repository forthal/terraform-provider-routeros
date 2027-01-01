package routeros

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// validateWifiConnectPriority is for the priority to accept a client, and the one to hold it.
func validateWifiConnectPriority(v any, k string) ([]string, []error) {
	s, ok := v.(string)
	if s == "" && ok {
		return nil, nil
	}
	for _, part := range strings.SplitN(s, "/", 2) {
		if _, err := strconv.ParseUint(part, 10, 32); err != nil {
			return nil, []error{fmt.Errorf("expected %s to be a number from 0 to 4294967295, or two with a / between them (0/1), "+
				"got %q", k, v)}
		}
	}
	return nil, nil
}

// wifiTimeBetween is ValidationDurationBetween for limits that are no whole seconds, or that do not
// fit into an int of a 32-bit system. The limits are as RouterOS writes them.
func wifiTimeBetween(shortest, longest string) func(any, string) ([]string, []error) {
	return func(v any, k string) ([]string, []error) {
		s, _ := v.(string)
		lo, errLo := ParseDuration(shortest, time.Second)
		hi, errHi := ParseDuration(longest, time.Second)
		if d, err := ParseDuration(s, time.Second); errors.Join(errLo, errHi, err) != nil || d < lo || d > hi {
			return nil, []error{fmt.Errorf("expected %s to be a time from %s to %s, got %q", k, shortest, longest, v)}
		}
		return nil, nil
	}
}

// validateWifiReselectInterval is validateWifiTimes with the limits of RouterOS for each time.
func validateWifiReselectInterval(v any, k string) ([]string, []error) {
	if warnings, errs := validateWifiTimes(v, k); errs != nil || v == "" {
		return warnings, errs
	}
	for _, part := range strings.Split(v.(string), "..") {
		if _, errs := wifiTimeBetween("1s", "42w6d")(part, k); errs != nil {
			return nil, errs
		}
	}
	return nil, nil
}

// validateWifiAccessType is for what a client has to do for access: a type, and after a colon the
// address of the page.
func validateWifiAccessType(v any, k string) ([]string, []error) {
	s, _ := v.(string)
	name, _, _ := strings.Cut(s, ":")
	return validation.StringInSlice([]string{"dns-redirection", "https-redirection", "online-enrollment", "terms-and-conditions"},
		false)(name, k)
}

// validateWifiTimes is for a time, or the first and the last of a range (1h..2h).
func validateWifiTimes(v any, k string) ([]string, []error) {
	s, ok := v.(string)
	if s == "" && ok {
		return nil, nil
	}
	for _, part := range strings.SplitN(s, "..", 2) {
		if _, errs := ValidationTimeOr()(part, k); part == "" || strings.Contains(part, "..") || errs != nil {
			return nil, []error{fmt.Errorf("expected %s to be a time (90, 5m, 1d2h) or a range of two (1h..2h), got %q", k, v)}
		}
	}
	return nil, nil
}

// wifiTimesEqual compares each time of a range: 3600..7200 is 1h..2h.
func wifiTimesEqual(_, old, new string, _ *schema.ResourceData) bool {
	if old == "" || new == "" {
		return old == new
	}
	return slices.EqualFunc(strings.Split(old, ".."), strings.Split(new, ".."), sameSeconds)
}

// wifiTimeOrWordEqual is TimeValueEqual for a time that RouterOS shows as word when it is zero. Unlike
// timeOrWordEqual it does not take an empty text for zero, which is an attribute without a value here.
func wifiTimeOrWordEqual(word string) schema.SchemaDiffSuppressFunc {
	zero := func(s string) string {
		if s == word {
			return "0s"
		}
		return s
	}
	return func(_, old, new string, _ *schema.ResourceData) bool {
		return sameSeconds(zero(old), zero(new))
	}
}

// wifiNoFrequency is the form in which RouterOS shows the frequency 0.
func wifiNoFrequency(s string) string {
	if n, ok := parseWholeNumber(s); ok && n == 0 {
		return "disabled"
	}
	return s
}

// wifiHexadecimalEqual takes the same digits in small letters and in capitals for no change.
// HexEqual hides a removal.
func wifiHexadecimalEqual(_, old, new string, _ *schema.ResourceData) bool {
	return strings.EqualFold(old, new)
}
