package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceWirelessCap = "routeros_interface_wireless_cap.test"

// The CAP settings of a real router with the wireless package, left
// disabled so that it does not look for a CAPsMAN.
func TestAccInterfaceWirelessCapTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "wireless")
			testRestoreItem(t, "/interface/wireless/cap", nil, "enabled", "interfaces", "caps-man-addresses")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceWirelessCapConfig(`"wlan1", "wlan2"`, `"192.0.2.1", "192.0.2.2"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceWirelessCap, "enabled", "false"),
							resource.TestCheckResourceAttr(testInterfaceWirelessCap, "interfaces.#", "2"),
							resource.TestCheckResourceAttr(testInterfaceWirelessCap, "caps_man_addresses.0", "192.0.2.1"),
						),
					},
					{
						Config: testAccInterfaceWirelessCapConfig(`"wlan1"`, `"192.0.2.2", "192.0.2.1"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceWirelessCap, "interfaces.#", "1"),
							resource.TestCheckResourceAttr(testInterfaceWirelessCap, "caps_man_addresses.0", "192.0.2.2"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceWirelessCapConfig(interfaces, addresses string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_wireless_cap" "test" {
  enabled            = false
  interfaces         = [%s]
  caps_man_addresses = [%s]
}
`, providerConfig, interfaces, addresses)
}
