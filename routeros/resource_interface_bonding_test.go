package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceBondingAddress = "routeros_interface_bonding.test"

func TestAccInterfaceBondingTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bonding", "routeros_interface_bonding"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBondingConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBondingAddress),
							resource.TestCheckResourceAttr(testInterfaceBondingAddress, "name", "bonding-test"),
						),
					},
					{
						// RouterOS 7.26 takes lacp_strict; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.26"), nil },
						Config:   testAccInterfaceBondingLacpStrictConfig("true"),
						Check:    resource.TestCheckResourceAttr(testInterfaceBondingAddress, "lacp_strict", "true"),
					},
					{
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.26"), nil },
						Config:   testAccInterfaceBondingLacpStrictConfig("false"),
						Check:    resource.TestCheckResourceAttr(testInterfaceBondingAddress, "lacp_strict", "false"),
					},
				},
			})
		})
	}
}

func testAccInterfaceBondingConfig() string {
	return providerConfig + `

resource "routeros_interface_bonding" "test" {
  name   = "bonding-test"
  slaves =  ["ether3", "ether4"]
}
`
}

func testAccInterfaceBondingLacpStrictConfig(lacpStrict string) string {
	return providerConfig + `

resource "routeros_interface_bonding" "test" {
  name        = "bonding-test"
  mode        = "802.3ad"
  slaves      =  ["ether3", "ether4"]
  lacp_strict = ` + lacpStrict + `
}
`
}
