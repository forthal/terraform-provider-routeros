package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceVxlan = "routeros_interface_vxlan.test"

func TestAccInterfaceVxlanTest_bridge(t *testing.T) {
	// t.Parallel()
	for i, name := range testNames {
		// Another VNI each time: RouterOS 7.24.8 failed once to create an interface
		// with the VNI of one just removed.
		vni := []string{"10", "12"}[i]
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/vxlan", "routeros_interface_vxlan"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceVxlanConfig(vni),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceVxlan),
							resource.TestCheckResourceAttr(testInterfaceVxlan, "name", "vxlan1-test"),
							resource.TestCheckResourceAttr(testInterfaceVxlan, "vni", vni),
						),
					},
					{
						Config: testAccInterfaceVxlanBridgeConfig(vni, `
  bridge      = routeros_interface_bridge.test.name
  bridge_pvid = 20
  ttl         = "64"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceVxlan, "bridge", "vxlan-test-bridge"),
							resource.TestCheckResourceAttr(testInterfaceVxlan, "bridge_pvid", "20"),
							resource.TestCheckResourceAttr(testInterfaceVxlan, "ttl", "64"),
						),
					},
					{
						// Removing bridge takes the interface out of the bridge: RouterOS rejects an empty value.
						Config: testAccInterfaceVxlanBridgeConfig(vni, `
  ttl = "auto"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceVxlan, "/interface/vxlan", "bridge", ""),
							resource.TestCheckResourceAttr(testInterfaceVxlan, "ttl", "auto"),
						),
					},
				},
			})

		})
	}
}

func testAccInterfaceVxlanConfig(vni string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_vxlan" "test" {
  name = "vxlan1-test"
  vni  = %v
}
`, providerConfig, vni)
}

func testAccInterfaceVxlanBridgeConfig(vni, attrs string) string {
	return providerConfig + `
resource "routeros_interface_bridge" "test" {
  name = "vxlan-test-bridge"
}

resource "routeros_interface_vxlan" "test" {
  name = "vxlan1-test"
  vni  = ` + vni + attrs + `
}
`
}
