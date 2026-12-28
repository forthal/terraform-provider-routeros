package routeros

import (
	"fmt"
	"regexp"
)

var (
	reIsisArea     = regexp.MustCompile(`^[0-9A-Fa-f]{2}(\.[0-9A-Fa-f]{4}){0,6}$`)
	reIsisSystemId = regexp.MustCompile(`^[0-9A-Fa-f]{4}(\.[0-9A-Fa-f]{4}){2}$`)
)

func validateIsisArea(i interface{}, k string) ([]string, []error) {
	if v, _ := i.(string); !reIsisArea.MatchString(v) {
		return nil, []error{fmt.Errorf("%s: %q is not an area such as 49.0001: two hexadecimal digits, and groups of four", k, v)}
	}
	return nil, nil
}

func validateIsisSystemId(i interface{}, k string) ([]string, []error) {
	if v, _ := i.(string); !reIsisSystemId.MatchString(v) {
		return nil, []error{fmt.Errorf("%s: %q is not a number such as 0000.0000.0001: three groups of four hexadecimal digits", k, v)}
	}
	return nil, nil
}
