package routeros

import (
	"strings"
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
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/tool/romon/port", "routeros_tool_romon_port"),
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
							testCheckRouterItemNoValue(testToolRomonPort, path, "secrets", true),
						),
					},
				},
			})
		})
	}
}

// The entry every router has: taken over, changed and left on the router.
func TestAccToolRomonPortTest_all(t *testing.T) {
	const path = "/tool/romon/port"
	testRestoreItem(t, path, []string{"interface=all"}, "cost", "forbid", "secrets")
	config := func(attributes string) string {
		return strings.Replace(testAccToolRomonPortConfig(attributes), `"ether3"`, `"all"`, 1)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: func(*terraform.State) error {
					_, err := testReadItem(path, []string{"interface=all"})
					return err
				},
				Steps: []resource.TestStep{
					{
						Config: config(`cost = 150
comment = "t028"
secrets = ["t028-b", "t028-a"]`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testToolRomonPort),
							testCheckRouterItemAttr(testToolRomonPort, path, "cost", "150"),
							testCheckRouterItemAttr(testToolRomonPort, path, "comment", "t028"),
							testCheckRouterItemList(testToolRomonPort, path, "secrets", []string{"t028-b", "t028-a"}, true),
						),
					},
					{
						ResourceName:      testToolRomonPort,
						ImportState:       true,
						ImportStateId:     "interface=all",
						ImportStateVerify: true,
					},
					{
						Config: config(`cost = 160
forbid = true
disabled = false
secrets = []`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testToolRomonPort, path, "cost", "160"),
							testCheckRouterItemNoValue(testToolRomonPort, path, "comment", false),
							testCheckRouterItemAttr(testToolRomonPort, path, "forbid", "true"),
							testCheckRouterItemNoValue(testToolRomonPort, path, "secrets", true),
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
