package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testVlanAddress = "routeros_interface_vlan.vlan900"
const testVlanName = "VLAN_900_TEST"

func TestAccInterfaceVlanTest(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/vlan", "routeros_interface_vlan"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceVlanConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testVlanAddress),
							resource.TestCheckResourceAttr(testVlanAddress, "name", testVlanName),
						),
					},
					{
						// RouterOS 7.25 takes forced_mac_address; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config:   testAccInterfaceVlanForcedMacConfig(`forced_mac_address = "02:00:00:00:09:00"`),
						Check:    resource.TestCheckResourceAttr(testVlanAddress, "forced_mac_address", "02:00:00:00:09:00"),
					},
					{
						// Removing it unsets it: RouterOS rejects an empty value.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config:   testAccInterfaceVlanForcedMacConfig(""),
						Check:    testCheckRouterItemAttr(testVlanAddress, "/interface/vlan", "forced-mac-address", ""),
					},
				},
			})

		})
	}
}

func testAccInterfaceVlanConfig() string {
	return providerConfig + `

resource "routeros_interface_vlan" "vlan900" {
	name      = "VLAN_900_TEST"
	vlan_id   = 900
	disabled  = true
	interface = "bridge"
}
`
}

func testAccInterfaceVlanForcedMacConfig(attr string) string {
	return providerConfig + `

resource "routeros_interface_vlan" "vlan900" {
	name      = "VLAN_900_TEST"
	vlan_id   = 900
	disabled  = true
	interface = "bridge"
	` + attr + `
}
`
}
