package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetSwitch = "routeros_interface_ethernet_switch.test"

// The settings of the switch chip (switch1, .id *0) of a real router.
func TestAccInterfaceEthernetSwitchTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "switch")
			testRestoreItem(t, "/interface/ethernet/switch", []string{"name=switch1"}, "cpu-flow-control")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetSwitchConfig(false),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitch, "id", "*0"),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitch, "name", "switch1"),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitch, "cpu_flow_control", "false"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitch, "/interface/ethernet/switch",
								"cpu-flow-control", "false"),
						),
					},
					{
						Config: testAccInterfaceEthernetSwitchConfig(true),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceEthernetSwitch, "/interface/ethernet/switch",
								"cpu-flow-control", "true"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceEthernetSwitchConfig(flowControl bool) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_ethernet_switch" "test" {
  name             = "switch1"
  cpu_flow_control = %v
}
`, providerConfig, flowControl)
}
