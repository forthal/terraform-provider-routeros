package routeros

import (
	"log"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// How a time attribute is compared depends on what leaving it out means:
//
//   - TimeEqual: left out, the attribute keeps the value of the router
//     (ADR-0003, decision 8). This is the one to use for a new attribute.
//   - TimeValueEqual: left out, the attribute shows a change, to its Default
//     where it has one. For attributes that were released that way.
//   - TimeLeftEqual: RouterOS counts the time down.

// sameTime tells whether two values of a time argument are the same time:
// 1m, 60s, 60 (in baseUnits) and 00:01:00. Several times (1s/1s) are compared
// one by one. A word RouterOS takes in place of a time (auto, none,
// unlimited) is the same as itself only.
func sameTime(old, new string, baseUnits time.Duration) bool {
	if old == new {
		return true
	}
	if !startsWithNumber(old) || !startsWithNumber(new) {
		return false
	}

	oldSet, newSet := strings.FieldsFunc(old, split), strings.FieldsFunc(new, split)
	if len(oldSet) != len(newSet) {
		return false
	}
	for i := range oldSet {
		o, n, ok := parseTimes(oldSet[i], newSet[i], baseUnits)
		if !ok || o != n {
			return false
		}
	}
	return true
}

func startsWithNumber(s string) bool {
	return s != "" && (s[0] == '.' || '0' <= s[0] && s[0] <= '9')
}

// parseTimes is not ok when one of the values is no time: the change is
// shown then.
func parseTimes(old, new string, baseUnits time.Duration) (o, n time.Duration, ok bool) {
	o, err := ParseDuration(old, baseUnits)
	if err == nil {
		n, err = ParseDuration(new, baseUnits)
	}
	if err != nil {
		log.Printf("[WARN] [Time] %v; not suppressing the diff %q -> %q", err, old, new)
		return 0, 0, false
	}
	return o, n, true
}

// TimeValueEqual compares the values only: an attribute removed from the
// configuration shows a change.
func TimeValueEqual(_, old, new string, _ *schema.ResourceData) bool {
	return sameTime(old, new, time.Second)
}

// TimeLeftEqual is for a time that RouterOS counts down: it reads back what is
// left of it, so 4m59s is no change for a configured 5m. A longer time in the
// configuration looks the same and is not shown either.
func TimeLeftEqual(_, old, new string, _ *schema.ResourceData) bool {
	if old == new {
		return true
	}
	if !startsWithNumber(old) || !startsWithNumber(new) {
		return false
	}
	left, configured, ok := parseTimes(old, new, time.Second)
	return ok && configured >= left
}

// buttonHoldTimeEqual compares the hold-time of a RouterBOARD button, and
// keeps the value of the router where it is left out.
var buttonHoldTimeEqual = NotUserProvidedOr(func(_, old, new string, _ *schema.ResourceData) bool {
	return sameHoldTime(old, new)
})

// sameHoldTime compares ranges of times: RouterOS reads 10s back as 10s..1m,
// up to the longest time it takes.
func sameHoldTime(old, new string) bool {
	oldMin, oldMax := holdTimeRange(old)
	newMin, newMax := holdTimeRange(new)
	return sameTime(oldMin, newMin, time.Second) && sameTime(oldMax, newMax, time.Second)
}

func holdTimeRange(s string) (from, to string) {
	from, to, found := strings.Cut(s, "..")
	if !found {
		to = "1m"
	}
	return from, to
}
