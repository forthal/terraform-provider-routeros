package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetSwitchVlan = "routeros_interface_ethernet_switch_vlan.test"

// A VLAN of the switch chip of a real router.
func TestAccInterfaceEthernetSwitchVlan_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			// Not every switch chip has the VLAN table: an IPQ-PPE (hAP ax3) refuses it.
			testRequireHardware(t, "switch-vlan")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: testCheckResourceDestroy("/interface/ethernet/switch/vlan",
					"routeros_interface_ethernet_switch_vlan"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetSwitchVlanConfig(100, `"ether2", "ether3"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceEthernetSwitchVlan),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchVlan, "vlan_id", "100"),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchVlan, "ports.#", "2"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchVlan, "/interface/ethernet/switch/vlan",
								"ports", "ether2,ether3"),
						),
					},
					{
						Config: testAccInterfaceEthernetSwitchVlanConfig(200, `"ether3"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceEthernetSwitchVlan, "/interface/ethernet/switch/vlan",
								"vlan-id", "200"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchVlan, "/interface/ethernet/switch/vlan",
								"ports", "ether3"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceEthernetSwitchVlanConfig(vlan int, ports string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_ethernet_switch_vlan" "test" {
  switch  = "switch1"
  vlan_id = %d
  ports   = [%s]
}
`, providerConfig, vlan, ports)
}
