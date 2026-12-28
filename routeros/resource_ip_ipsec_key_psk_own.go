package routeros

import (
	"fmt"
	"regexp"
)

var rePsk = regexp.MustCompile(`^([0-9A-Fa-f]{2}){128,}$`)

// validatePsk takes a key of 128 bytes and more, as RouterOS does. Terraform shows the message of a validation as it is,
// so it does not have the value.
func validatePsk(i interface{}, k string) ([]string, []error) {
	if v, ok := i.(string); !ok || !rePsk.MatchString(v) {
		return nil, []error{fmt.Errorf("%s must have at least 256 hexadecimal digits, in pairs", k)}
	}
	return nil, nil
}
