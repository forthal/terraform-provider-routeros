package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// secondary_frequency takes what RouterOS's syntax does,
// SecondaryChannel[,SecondaryFrequency] with a channel of auto or
// 0..4294967295, and what a hAP ac3 parses (5775,5795, auto,5795) but not
// what it refuses on the element (5775,abc). The word "integer", the only
// value the old validation took, is not a channel.
func TestInterfaceWirelessSecondaryFrequency(t *testing.T) {
	s := ResourceInterfaceWireless().Schema["secondary_frequency"]
	if s.Type != schema.TypeList {
		t.Fatalf("type %v, want a list", s.Type)
	}
	validate := s.Elem.(*schema.Schema).ValidateFunc
	for v, ok := range map[string]bool{"5775": true, "auto": true, "0": true, "4294967295": true,
		"abc": false, "integer": false, "": false, "5775,5795": false, "-1": false} {
		if _, errs := validate(v, "secondary_frequency.0"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
	// RouterOS reads 5775,5795 back; the list is written back so.
	if got := ListToString([]interface{}{"5775", "5795"}); got != "5775,5795" {
		t.Errorf("written as %q", got)
	}
}
