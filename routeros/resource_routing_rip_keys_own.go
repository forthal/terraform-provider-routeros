package routeros

import (
	"fmt"
	"time"
)

// validateDateTime takes a date with a time as RouterOS shows it: it takes the number 0, too, and shows 1970 then.
func validateDateTime(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if t, err := time.Parse(time.DateTime, v); err != nil || t.Format(time.DateTime) != v {
		return nil, []error{fmt.Errorf("%s: %q is not a date with a time, such as 2030-01-31 00:00:00", k, v)}
	}
	return nil, nil
}
