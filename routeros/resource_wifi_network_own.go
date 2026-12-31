package routeros

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// validateWifiConnectPriority is for the priority to accept a client, and the one to hold it.
var validateWifiConnectPriority = validation.StringMatch(regexp.MustCompile(`^(\d+(/\d+)?)?$`),
	"has to be a number, or two with a / between them (0/1)")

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
