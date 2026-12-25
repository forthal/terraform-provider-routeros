package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceBridgeHost = "routeros_interface_bridge_host.test"

func TestAccInterfaceBridgeHostTest_basic(t *testing.T) {
	const path = "/interface/bridge/host"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_host"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBridgeHostConfig(`interface = routeros_interface_bridge_port.ether3.interface
mac_address = "02:00:00:00:00:ab"
vid = 10
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgeHost),
							resource.TestCheckResourceAttr(testInterfaceBridgeHost, "dynamic", "false"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "bridge", "t028"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "interface", "ether3"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "mac-address", "02:00:00:00:00:AB"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "vid", "10"),
						),
					},
					{
						ResourceName:      testInterfaceBridgeHost,
						ImportState:       true,
						ImportStateId:     "mac-address=02:00:00:00:00:AB",
						ImportStateVerify: true,
					},
					{
						Config: testAccInterfaceBridgeHostConfig(`interface = routeros_interface_bridge_port.ether4.interface
mac_address = "02:00:00:00:00:cd"
disabled = true`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "interface", "ether4"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "mac-address", "02:00:00:00:00:CD"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "vid", "10"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "disabled", "true"),
						),
					},
				},
			})
		})
	}
}

// The simplest entry: a bridge without VLAN filtering, and no VLAN ID.
func TestAccInterfaceBridgeHostTest_noVlan(t *testing.T) {
	const path = "/interface/bridge/host"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_host"),
				Steps: []resource.TestStep{
					{
						Config: providerConfig + `
resource "routeros_interface_bridge" "test" {
  name = "t028"
}

resource "routeros_interface_bridge_port" "ether3" {
  bridge    = routeros_interface_bridge.test.name
  interface = "ether3"
}

resource "routeros_interface_bridge_host" "test" {
  bridge      = routeros_interface_bridge.test.name
  interface   = routeros_interface_bridge_port.ether3.interface
  mac_address = "02:00:00:00:00:AB"
}
`,
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgeHost),
							resource.TestCheckResourceAttr(testInterfaceBridgeHost, "dynamic", "false"),
							resource.TestCheckNoResourceAttr(testInterfaceBridgeHost, "vid"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "mac-address", "02:00:00:00:00:AB"),
							testCheckRouterItemAttr(testInterfaceBridgeHost, path, "vid", ""),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceBridgeHostConfig(attributes string) string {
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

resource "routeros_interface_bridge_port" "ether4" {
  bridge    = routeros_interface_bridge.test.name
  interface = "ether4"
}

resource "routeros_interface_bridge_host" "test" {
bridge = routeros_interface_bridge.test.name
` + attributes + `
}
`
}
