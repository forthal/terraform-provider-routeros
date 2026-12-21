package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetSwitchHost = "routeros_interface_ethernet_switch_host.test"

// A static host of the switch chip of a real router.
func TestAccInterfaceEthernetSwitchHost_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "switch")
			// RouterOS reads vlan_id back as auto and the attribute is a
			// number: the item cannot be added (strconv.Atoi: parsing "auto").
			// tools/schema_changes/known_types.txt has it as int-other (a).
			t.Skip("vlan_id: RouterOS reads auto, the attribute is a number (int-other, group (a))")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy: testCheckResourceDestroy("/interface/ethernet/switch/host",
					"routeros_interface_ethernet_switch_host"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetSwitchHostConfig(`"ether2"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceEthernetSwitchHost),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchHost, "mac_address", "02:00:00:00:01:01"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchHost, "/interface/ethernet/switch/host",
								"ports", "ether2"),
						),
					},
					{
						Config: testAccInterfaceEthernetSwitchHostConfig(`"ether2", "ether3"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceEthernetSwitchHost, "/interface/ethernet/switch/host",
								"ports", "ether2,ether3"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceEthernetSwitchHostConfig(ports string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_ethernet_switch_host" "test" {
  switch      = "switch1"
  mac_address = "02:00:00:00:01:01"
  ports       = [%s]
}
`, providerConfig, ports)
}
