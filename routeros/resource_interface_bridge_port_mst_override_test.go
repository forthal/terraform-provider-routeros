package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceBridgePortMstOverride = "routeros_interface_bridge_port_mst_override.test"

func TestAccInterfaceBridgePortMstOverrideTest_basic(t *testing.T) {
	const path = "/interface/bridge/port/mst-override"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_port_mst_override"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBridgePortMstOverrideConfig(`priority = "0x20"
internal_path_cost = 100
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgePortMstOverride),
							testCheckRouterItemAttr(testInterfaceBridgePortMstOverride, path, "interface", "ether3"),
							testCheckRouterItemAttr(testInterfaceBridgePortMstOverride, path, "identifier", "1"),
							testCheckRouterItemAttr(testInterfaceBridgePortMstOverride, path, "priority", "0x20"),
							testCheckRouterItemAttr(testInterfaceBridgePortMstOverride, path, "internal-path-cost", "100"),
						),
					},
					{
						ResourceName:      testInterfaceBridgePortMstOverride,
						ImportState:       true,
						ImportStateId:     "comment=t028",
						ImportStateVerify: true,
					},
					{
						// The path cost is left out and stays.
						Config: testAccInterfaceBridgePortMstOverrideConfig(`priority = "240"
disabled = true`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceBridgePortMstOverride, path, "priority", "0xf0"),
							testCheckRouterItemAttr(testInterfaceBridgePortMstOverride, path, "internal-path-cost", "100"),
							testCheckRouterItemAttr(testInterfaceBridgePortMstOverride, path, "disabled", "true"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceBridgePortMstOverrideConfig(attributes string) string {
	return providerConfig + `
resource "routeros_interface_bridge" "test" {
  name           = "t028"
  protocol_mode  = "mstp"
  vlan_filtering = true
}

resource "routeros_interface_bridge_port" "ether3" {
  bridge    = routeros_interface_bridge.test.name
  interface = "ether3"
}

resource "routeros_interface_bridge_msti" "test" {
  bridge       = routeros_interface_bridge.test.name
  identifier   = 1
  vlan_mapping = ["10"]
}

resource "routeros_interface_bridge_port_mst_override" "test" {
interface = routeros_interface_bridge_port.ether3.interface
identifier = routeros_interface_bridge_msti.test.identifier
` + attributes + `
}
`
}
