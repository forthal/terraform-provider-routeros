package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceWireless = "routeros_interface_wireless.test"

// A virtual AP on wlan1 of a real router with the wireless package.
func TestAccInterfaceWirelessTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "wireless")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wireless", "routeros_interface_wireless"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceWirelessConfig("guests"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceWireless),
							resource.TestCheckResourceAttr(testInterfaceWireless, "name", "wlan-guest"),
							resource.TestCheckResourceAttr(testInterfaceWireless, "master_interface", "wlan1"),
							resource.TestCheckResourceAttr(testInterfaceWireless, "security_profile", "test-profile"),
							testCheckRouterItemAttr(testInterfaceWireless, "/interface/wireless", "ssid", "guests"),
							testCheckRouterItemAttr(testInterfaceWireless, "/interface/wireless", "mode", "ap-bridge"),
						),
					},
					{
						Config: testAccInterfaceWirelessConfig("visitors"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceWireless, "/interface/wireless", "ssid", "visitors"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceWirelessConfig(ssid string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_wireless_security_profiles" "test" {
  name                 = "test-profile"
  mode                 = "dynamic-keys"
  authentication_types = ["wpa-psk", "wpa2-psk"]
  wpa_pre_shared_key   = "wpa_psk_key"
  wpa2_pre_shared_key  = "wpa2_psk_key"
}

resource "routeros_interface_wireless" "test" {
  security_profile = routeros_interface_wireless_security_profiles.test.name
  mode             = "ap-bridge"
  master_interface = "wlan1"
  name             = "wlan-guest"
  ssid             = %q
  basic_rates_ag   = ["6Mbps", "9Mbps"]
  disabled         = true
}
`, providerConfig, ssid)
}
