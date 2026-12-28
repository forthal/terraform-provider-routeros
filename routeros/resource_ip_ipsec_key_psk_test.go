package routeros

import (
	"strings"
	"testing"
)

// The message of a refused key does not have the key: Terraform shows it as it is.
func TestPskKey(t *testing.T) {
	for v, ok := range map[string]bool{
		strings.Repeat("0a", 128): true, strings.Repeat("0A", 200): true, strings.Repeat("0a", 127): false, strings.Repeat("0a", 128) + "0": false,
		strings.Repeat("xy", 128): false, "S3cret035": false,
	} {
		_, errs := validatePsk(v, "key")
		if (len(errs) == 0) != ok {
			t.Errorf("validatePsk with %d characters: %v, want it taken: %v", len(v), errs, ok)
		}
		if len(errs) > 0 && strings.Contains(errs[0].Error(), v) {
			t.Errorf("the message has the key: %v", errs)
		}
	}
}
