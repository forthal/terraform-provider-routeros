package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetSwitchRule = "routeros_interface_ethernet_switch_rule.test"

// A rule of the switch chip of a real router. RouterOS keeps the order of
// ports and reads an address back with a netmask (192.0.2.1/32 as
// 192.0.2.1/255.255.255.255), which the test writes as RouterOS reads it.
func TestAccInterfaceEthernetSwitchRule_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "switch")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: testCheckResourceDestroy("/interface/ethernet/switch/rule",
					"routeros_interface_ethernet_switch_rule"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetSwitchRuleConfig(`"ether2", "ether3"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceEthernetSwitchRule),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchRule, "ports.#", "2"),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchRule, "ports.0", "ether2"),
							resource.TestCheckTypeSetElemAttr(testInterfaceEthernetSwitchRule, "new_dst_ports.*", "ether4"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchRule, "/interface/ethernet/switch/rule",
								"ports", "ether2,ether3"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchRule, "/interface/ethernet/switch/rule",
								"dst-address", "192.0.2.1/255.255.255.255"),
						),
					},
					{
						Config: testAccInterfaceEthernetSwitchRuleConfig(`"ether3", "ether2"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchRule, "ports.0", "ether3"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchRule, "/interface/ethernet/switch/rule",
								"ports", "ether3,ether2"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceEthernetSwitchRuleConfig(ports string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_ethernet_switch_rule" "test" {
  switch          = "switch1"
  ports           = [%s]
  mac_protocol    = "ip"
  dst_address     = "192.0.2.1/255.255.255.255"
  src_mac_address = "02:00:00:00:01:01/FF:FF:FF:FF:FF:FF"
  new_dst_ports   = ["ether4"]
  disabled        = true
}
`, providerConfig, ports)
}
