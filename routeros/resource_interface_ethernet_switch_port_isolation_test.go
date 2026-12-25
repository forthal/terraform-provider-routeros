package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetSwitchPortIsolation = "routeros_interface_ethernet_switch_port_isolation.test"

// Port isolation on the switch chip of a real router: ether2 forwards only
// to the ports given. RouterOS keeps them as given (a list, see
// tools/schema_changes/known_types.txt).
func TestAccInterfaceEthernetSwitchPortIsolationTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "switch")
			testRestoreItem(t, "/interface/ethernet/switch/port-isolation", []string{"name=ether2"},
				"!forwarding-override")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetSwitchPortIsolationConfig(`"ether3"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceEthernetSwitchPortIsolation),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchPortIsolation, "switch", "switch1"),
							testCheckRouterItemValues(testInterfaceEthernetSwitchPortIsolation,
								"/interface/ethernet/switch/port-isolation", "forwarding-override", "ether3"),
						),
					},
					{
						Config: testAccInterfaceEthernetSwitchPortIsolationConfig(`"ether3", "ether4"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemValues(testInterfaceEthernetSwitchPortIsolation,
								"/interface/ethernet/switch/port-isolation", "forwarding-override", "ether3", "ether4"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceEthernetSwitchPortIsolationConfig(ports string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_ethernet_switch_port_isolation" "test" {
  name                = "ether2"
  forwarding_override = [%v]
}
`, providerConfig, ports)
}
