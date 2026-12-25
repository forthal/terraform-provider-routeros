package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceWirelessConnectList = "routeros_interface_wireless_connect_list.test"

// A connect-list rule on wlan1 of a real router with the wireless package.
func TestAccInterfaceWirelessConnectListTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "wireless")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: testCheckResourceDestroy("/interface/wireless/connect-list",
					"routeros_interface_wireless_connect_list"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceWirelessConnectListConfig("-80..-40"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceWirelessConnectList),
							resource.TestCheckResourceAttr(testInterfaceWirelessConnectList, "interface", "wlan1"),
							resource.TestCheckResourceAttr(testInterfaceWirelessConnectList, "mac_address", "02:00:00:00:01:01"),
							testCheckRouterItemAttr(testInterfaceWirelessConnectList, "/interface/wireless/connect-list",
								"signal-range", "-80..-40"),
							testCheckRouterItemAttr(testInterfaceWirelessConnectList, "/interface/wireless/connect-list",
								"iw-realms", "t012a:not-specified"),
						),
					},
					{
						Config: testAccInterfaceWirelessConnectListConfig("-90..-30"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceWirelessConnectList, "/interface/wireless/connect-list",
								"signal-range", "-90..-30"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceWirelessConnectListConfig(signal string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_wireless_connect_list" "test" {
  interface         = "wlan1"
  mac_address       = "02:00:00:00:01:01"
  signal_range      = %q
  wireless_protocol = "802.11"
  iw_realms         = ["t012a:not-specified"]
  connect           = false
}
`, providerConfig, signal)
}
