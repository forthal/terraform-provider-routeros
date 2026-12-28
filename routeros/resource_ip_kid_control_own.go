package routeros

import (
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// hoursOf reads a time of day with a start and an end, such as 7h-21h or 07:00:00-21:30:00.
func hoursOf(s string) (start, end time.Duration, ok bool) {
	from, to, ok := strings.Cut(s, "-")
	if !ok || from == "" || to == "" {
		return 0, 0, false
	}
	start, err1 := ParseDuration(from, time.Second)
	end, err2 := ParseDuration(to, time.Second)
	return start, end, err1 == nil && err2 == nil
}

// validateHours takes the hours of a day, with the start before the end.
func validateHours(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	start, end, ok := hoursOf(v)
	switch {
	case !ok:
		return nil, []error{fmt.Errorf("%s = %q must be a start and an end, such as 7h-21h", k, v)}
	case start >= end || end > 24*time.Hour:
		return nil, []error{fmt.Errorf("%s = %q must start before it ends, and end at 24h at the latest: "+
			"hours over midnight are two values, one for each day", k, v)}
	}
	return nil, nil
}

// hoursEqual compares the hours of a day however they are written: 7h-21h is 07:00:00-21:00:00.
func hoursEqual(k, old, new string, d *schema.ResourceData) bool {
	return ListEqual(func(s string) string {
		start, end, ok := hoursOf(s)
		if !ok {
			return s
		}
		return start.String() + "-" + end.String()
	})(k, old, new, d)
}
