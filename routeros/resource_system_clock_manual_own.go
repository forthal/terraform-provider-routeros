package routeros

import (
	"fmt"
	"regexp"
)

var reUtcOffset = regexp.MustCompile(`^[+-](0\d|1\d|2[0-3]):[0-5]\d$`)

// validateUtcOffset takes an offset as RouterOS shows it. It takes 0, no and none, too, and shows +00:00 then.
func validateUtcOffset(i interface{}, k string) ([]string, []error) {
	if v, _ := i.(string); !reUtcOffset.MatchString(v) {
		return nil, []error{fmt.Errorf("%s: %q is not an offset such as +01:00 or -03:30", k, v)}
	}
	return nil, nil
}
