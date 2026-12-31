package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestWatchAddress(t *testing.T) {
	for v, ok := range map[string]bool{
		"none": true, "192.0.2.1": true, "2001:db8::1": true, "::1": true, "fe80::1%ether1": true,
		"": false, "fe80::1": false, "router.example.com": false, "192.0.2.0/24": false,
	} {
		if _, errs := validateWatchAddress(v, "watch_address"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
	for _, tt := range []struct {
		old, new string
		equal    bool
	}{
		{"::1%*0", "::1", true}, {"2001:db8::1%*0", "2001:DB8:0::1", true}, {"192.0.2.1", "192.0.2.1", true},
		{"::1%*0", "::2", false}, {"fe80::1%ether1", "fe80::1%ether2", false}, {"none", "::1", false}, {"::1%*0", "none", false}, {"", "", false},
	} {
		if got := watchAddressEqual("", tt.old, tt.new, nil); got != tt.equal {
			t.Errorf("%q and %q: %v", tt.old, tt.new, got)
		}
	}
}

// The router restarts when the address does not answer, so the test takes only addresses of the router itself.
func TestAccSystemWatchdogAddress(t *testing.T) {
	step := func(line, want string) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf("%s\nresource \"routeros_system_watchdog\" \"test\" {\n  %s\n}\n", providerConfig, line),
			Check:  testCheckMenuValue("/system/watchdog", "watch-address", want),
		}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testWithUsed(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					testRestoreItem(t, "/system/watchdog", nil, "watch-address")
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					step(`watch_address = "127.0.0.1"`, "127.0.0.1"),
					step(`watch_address = "::1"`, "::1%*0"),
					step("", "none"),
				},
			})
		})
	}
}
