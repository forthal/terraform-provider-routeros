package routeros

import (
	"fmt"
	"strconv"
)

// validateNumberOrWord takes word, or a number between least and most as RouterOS writes it: not 010 or +1, which would
// show a change in every plan. The limits are int64, as those of ValidationInt: 4294967295 is more than an int of a
// 32-bit system.
func validateNumberOrWord(word string, least, most int64) func(v any, name string) ([]string, []error) {
	return func(i interface{}, k string) ([]string, []error) {
		v, _ := i.(string)
		if v == word {
			return nil, nil
		}
		if n, err := strconv.ParseInt(v, 10, 64); err != nil || strconv.FormatInt(n, 10) != v || n < least || n > most {
			return nil, []error{fmt.Errorf("%s = %q must be %s or a number from %d to %d", k, v, word, least, most)}
		}
		return nil, nil
	}
}
