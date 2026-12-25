package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testCapsManAccessList = "routeros_capsman_access_list.test"

func TestAccCapsManAccessListTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/caps-man/access-list", "routeros_capsman_access_list"),
				Steps: []resource.TestStep{
					{
						Config: testAccCapsManAccessListConfig(name),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testCapsManAccessList),
							resource.TestCheckResourceAttr(testCapsManAccessList, "mac_address", "00:11:22:00:00:00"),
							resource.TestCheckResourceAttr(testCapsManAccessList, "mac_address_mask", "FF:FF:FF:00:00:00"),
							resource.TestCheckResourceAttr(testCapsManAccessList, "action", "reject"),
						),
					},
					{
						// An update skips place_before; it used to dereference a nil schema.
						Config: strings.Replace(testAccCapsManAccessListConfig(name), `"reject"`, `"accept"`, 1),
						Check:  resource.TestCheckResourceAttr(testCapsManAccessList, "action", "accept"),
					},
				},
			})
		})
	}
}

func testAccCapsManAccessListConfig(name string) string {
	return fmt.Sprintf(`%v

resource "routeros_capsman_access_list" "test" {
  comment          = "access-list-%v"
  mac_address      = "00:11:22:00:00:00"
  mac_address_mask = "FF:FF:FF:00:00:00"
  action           = "reject"
}
`, providerConfig, name)
}
