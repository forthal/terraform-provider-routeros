package routeros

import (
	"strings"
	"testing"
)

// The message of a refused key does not have the key: Terraform shows it as it is.
func TestMacsecKeys(t *testing.T) {
	key := "00112233445566778899aabbccddeeff"
	for v, ok := range map[string]bool{
		key: true, strings.ToUpper(key): true, key + key: true, key + "00": false, key[1:]: false, "": false, strings.Replace(key, "f", "g", 1): false,
	} {
		_, errs := validateMacsecKey(v, "cak")
		if (len(errs) == 0) != ok {
			t.Errorf("validateMacsecKey with %d characters: %v, want it taken: %v", len(v), errs, ok)
		}
		if len(errs) > 0 && v != "" && strings.Contains(errs[0].Error(), v) {
			t.Errorf("the message has the key: %v", errs)
		}
	}
	for v, ok := range map[string]bool{"01": true, key: true, key + key: true, key + key + "00": false, "012": false, "": false, "0x01": false} {
		if _, errs := validateMacsecKeyName(v, "ckn"); (len(errs) == 0) != ok {
			t.Errorf("validateMacsecKeyName(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
	if !sameHexDigits("", strings.ToUpper(key), key, nil) || sameHexDigits("", "", "", nil) || sameHexDigits("", key, key+"00", nil) {
		t.Error("sameHexDigits does not compare the digits")
	}
}
