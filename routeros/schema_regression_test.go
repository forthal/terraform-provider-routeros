package routeros

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A netwatch entry that RouterOS reports without a "name" must be describable.
func TestNetwatchNameIsOptional(t *testing.T) {
	s := ResourceToolNetwatch().Schema[KeyName]
	if s.Required || !s.Optional {
		t.Fatal("netwatch name must be optional")
	}
}

// RouterOS reports the 5.5 Mbit/s 802.11b rate as "5.5Mbps".
func TestWirelessBasicRatesBAcceptsRouterOSValues(t *testing.T) {
	elem := ResourceInterfaceWireless().Schema["basic_rates_b"].Elem.(*schema.Schema)
	for _, v := range []string{"1Mbps", "2Mbps", "5.5Mbps", "11Mbps"} {
		if d := elem.ValidateDiagFunc(v, cty.Path{}); d.HasError() {
			t.Errorf("%q must be valid: %v", v, d)
		}
	}
	if d := elem.ValidateDiagFunc("5Mbps", cty.Path{}); !d.HasError() {
		t.Error("5Mbps is not a RouterOS rate and must be rejected")
	}
}
