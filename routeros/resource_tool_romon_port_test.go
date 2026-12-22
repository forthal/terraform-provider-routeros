package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testToolRomonPort = "routeros_tool_romon_port.test"

func TestAccToolRomonPortTest_basic(t *testing.T) {
	const path = "/tool/romon/port"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/tool/romon/port", "routeros_tool_romon_port"),
				Steps: []resource.TestStep{
					{
						Config: testAccToolRomonPortConfig(`cost = 200
secrets = ["t028-b", "t028-a"]
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testToolRomonPort),
							resource.TestCheckResourceAttr(testToolRomonPort, "dynamic", "false"),
							testCheckRouterItemAttr(testToolRomonPort, path, "interface", "ether3"),
							testCheckRouterItemAttr(testToolRomonPort, path, "cost", "200"),
							testCheckRouterItemList(testToolRomonPort, path, "secrets", []string{"t028-b", "t028-a"}, true),
						),
					},
					{
						ResourceName:      testToolRomonPort,
						ImportState:       true,
						ImportStateId:     "interface=ether3",
						ImportStateVerify: true,
					},
					{
						// The entry every router has.
						ResourceName:  testToolRomonPort,
						ImportState:   true,
						ImportStateId: "interface=all",
						ImportStateCheck: func(states []*terraform.InstanceState) error {
							if len(states) != 1 || states[0].Attributes["interface"] != "all" {
								return fmt.Errorf("imported %v, want the entry for all", states)
							}
							return nil
						},
					},
					{
						// The order of the secrets is a change; the cost is left out and stays.
						Config: testAccToolRomonPortConfig(`forbid = true
disabled = true
secrets = ["t028-a", "t028-b"]`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testToolRomonPort, path, "forbid", "true"),
							testCheckRouterItemAttr(testToolRomonPort, path, "disabled", "true"),
							testCheckRouterItemAttr(testToolRomonPort, path, "cost", "200"),
							testCheckRouterItemList(testToolRomonPort, path, "secrets", []string{"t028-a", "t028-b"}, true),
						),
					},
					{
						Config: testAccToolRomonPortConfig(`forbid = false
secrets = []`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testToolRomonPort, path, "forbid", "false"),
							testCheckRouterItemAttr(testToolRomonPort, path, "secrets", ""),
						),
					},
				},
			})
		})
	}
}

func testAccToolRomonPortConfig(attributes string) string {
	return providerConfig + `
resource "routeros_tool_romon_port" "test" {
interface = "ether3"
` + attributes + `
}
`
}
