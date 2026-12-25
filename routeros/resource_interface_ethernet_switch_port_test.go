package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetSwitchPort = "routeros_interface_ethernet_switch_port.test"

// A port of the switch chip of a real router: ether2, never ether1, which
// carries the management traffic.
func TestAccInterfaceEthernetSwitchPortTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			// Not every switch chip has vlan_mode and default_vlan_id: an IPQ-PPE (hAP ax3) refuses it.
			testRequireHardware(t, "switch-vlan")
			testRestoreItem(t, "/interface/ethernet/switch/port", []string{"name=ether2"},
				"vlan-mode", "vlan-header", "default-vlan-id")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetSwitchPortConfig("secure", "100"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceEthernetSwitchPort),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchPort, "vlan_mode", "secure"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchPort, "/interface/ethernet/switch/port",
								"vlan-mode", "secure"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchPort, "/interface/ethernet/switch/port",
								"default-vlan-id", "100"),
						),
					},
					{
						Config: testAccInterfaceEthernetSwitchPortConfig("disabled", "auto"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceEthernetSwitchPort, "/interface/ethernet/switch/port",
								"vlan-mode", "disabled"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchPort, "/interface/ethernet/switch/port",
								"default-vlan-id", "auto"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceEthernetSwitchPortConfig(mode, vlan string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_ethernet_switch_port" "test" {
  name            = "ether2"
  vlan_mode       = %q
  default_vlan_id = %q
}
`, providerConfig, mode, vlan)
}
