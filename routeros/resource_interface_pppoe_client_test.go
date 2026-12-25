package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfacePPPoEClientAddress = "routeros_interface_pppoe_client.test"

func TestAccInterfacePPPoEClientTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/pppoe-client", "routeros_interface_pppoe_client"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfacePPPoEClientConfig(""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfacePPPoEClientAddress),
							resource.TestCheckResourceAttr(testInterfacePPPoEClientAddress, "name", "PPPoE-Out"),
							resource.TestCheckResourceAttr(testInterfacePPPoEClientAddress, "keepalive_timeout", "10"),
						),
					},
					// A number without quotes, as configurations wrote it when the attribute was a number.
					{
						Config: testAccInterfacePPPoEClientConfig(`keepalive_timeout = 20`),
						Check:  resource.TestCheckResourceAttr(testInterfacePPPoEClientAddress, "keepalive_timeout", "20"),
					},
					{
						Config: testAccInterfacePPPoEClientConfig(`keepalive_timeout = "disabled"`),
						Check:  resource.TestCheckResourceAttr(testInterfacePPPoEClientAddress, "keepalive_timeout", "disabled"),
					},
					// RouterOS writes 0 as disabled: no change.
					{
						Config:   testAccInterfacePPPoEClientConfig(`keepalive_timeout = 0`),
						PlanOnly: true,
					},
					{
						Config: testAccInterfacePPPoEClientConfig(`keepalive_timeout = 30`),
						Check:  resource.TestCheckResourceAttr(testInterfacePPPoEClientAddress, "keepalive_timeout", "30"),
					},
					// The state holds 0 or disabled, as the update read it.
					{
						Config: testAccInterfacePPPoEClientConfig(`keepalive_timeout = 0`),
						Check:  testCheckNumberOrWordZero(testInterfacePPPoEClientAddress, "keepalive_timeout", "disabled"),
					},
					{
						Config: testAccInterfacePPPoEClientConfig(""),
						Check:  resource.TestCheckResourceAttr(testInterfacePPPoEClientAddress, "keepalive_timeout", "10"),
					},
					// A number RouterOS stores as another value only gets a warning, as the
					// attribute was a number: the apply works and the plan shows a change, as before.
					{
						Config:             testAccInterfacePPPoEClientConfig(`keepalive_timeout = -1`),
						ExpectNonEmptyPlan: true,
					},
				},
			})
		})
	}
}

// A state written by the last release, where keepalive_timeout was a number and
// interface a string, is upgraded without a change.
func TestAccInterfacePPPoEClientTest_stateUpgrade(t *testing.T) {
	testAccStateUpgradeFromRelease(t, "/interface/pppoe-client", testInterfacePPPoEClientAddress,
		strings.Replace(testAccInterfacePPPoEClientConfig(`keepalive_timeout = 20`), `["ether1"]`, `"ether1"`, 1),
		testAccInterfacePPPoEClientConfig(`keepalive_timeout = 20`), "keepalive_timeout", "20",
		testAccInterfacePPPoEClientConfig(`keepalive_timeout = "disabled"`), "disabled")
}

func testAccInterfacePPPoEClientConfig(attrs string) string {
	return providerConfig + `

resource "routeros_interface_pppoe_client" "test" {
  interface    = ["ether1"]
  password     = "StrongPass"
  service_name = "pppoeservice"
  name         = "PPPoE-Out"
  disabled     = false
  user         = "MT-User"
  ` + attrs + `
}
`
}
