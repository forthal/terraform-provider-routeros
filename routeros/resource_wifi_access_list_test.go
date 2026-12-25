package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testWifiAccessList = "routeros_wifi_access_list.test"

func TestAccWifiAccessListTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wifi/access-list", "routeros_wifi_access_list"),
				Steps: []resource.TestStep{
					{
						Config: testAccWifiAccessListConfig(name),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testWifiAccessList),
							resource.TestCheckResourceAttr(testWifiAccessList, "mac_address", "00:11:22:00:00:00"),
							resource.TestCheckResourceAttr(testWifiAccessList, "mac_address_mask", "FF:FF:FF:00:00:00"),
							resource.TestCheckResourceAttr(testWifiAccessList, "action", "reject"),
						),
					},
					{
						// An update skips place_before; it used to dereference a nil schema.
						Config: strings.Replace(testAccWifiAccessListConfig(name), `"reject"`, `"accept"`, 1),
						Check:  resource.TestCheckResourceAttr(testWifiAccessList, "action", "accept"),
					},
				},
			})
		})
	}
}

func testAccWifiAccessListConfig(name string) string {
	return fmt.Sprintf(`%v

resource "routeros_wifi_access_list" "test" {
  comment          = "access-list-%v"
  mac_address      = "00:11:22:00:00:00"
  mac_address_mask = "FF:FF:FF:00:00:00"
  action           = "reject"
}
`, providerConfig, name)
}
