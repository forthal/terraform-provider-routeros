package routeros

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

var (
	reMacsecKey     = regexp.MustCompile(`^([0-9A-Fa-f]{32}|[0-9A-Fa-f]{64})$`)
	reMacsecKeyName = regexp.MustCompile(`^([0-9A-Fa-f]{2}){1,32}$`)
)

// validateMacsecKey takes a key of 128 or 256 bits. Terraform shows the message of a validation as it is, so it does not
// have the value.
func validateMacsecKey(i interface{}, k string) ([]string, []error) {
	if v, ok := i.(string); !ok || !reMacsecKey.MatchString(v) {
		return nil, []error{fmt.Errorf("%s must have 32 hexadecimal digits, or 64 for a cipher of 256 bits", k)}
	}
	return nil, nil
}

func validateMacsecKeyName(i interface{}, k string) ([]string, []error) {
	if v, ok := i.(string); !ok || !reMacsecKeyName.MatchString(v) {
		return nil, []error{fmt.Errorf("%s must have 2 to 64 hexadecimal digits, in pairs", k)}
	}
	return nil, nil
}

// sameHexDigits compares keys in hexadecimal digits. HexEqual is for numbers, and writes what is none into the log.
func sameHexDigits(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && strings.EqualFold(old, new)
}
