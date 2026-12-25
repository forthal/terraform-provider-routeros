package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testContainerEnvs = "routeros_container_envs.test"

func TestAccContainerEnvsTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/container/envs", "routeros_container_envs"),
				Steps: []resource.TestStep{
					{
						Config: testAccContainerEnvsConfig("first", true),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainerEnvs),
							resource.TestCheckResourceAttr(testContainerEnvs, "name", "test-envs"),
							resource.TestCheckResourceAttr(testContainerEnvs, "key", "TZ"),
							resource.TestCheckResourceAttr(testContainerEnvs, "value", "UTC"),
							resource.TestCheckResourceAttr(testContainerEnvs, "comment", "first"),
							resource.TestCheckResourceAttr(testContainerEnvs, "disabled", "true"),
						),
					},
					{
						Config: testAccContainerEnvsConfig("second", false),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testContainerEnvs, "comment", "second"),
							resource.TestCheckResourceAttr(testContainerEnvs, "disabled", "false"),
						),
					},
					{
						// RouterOS 7.20+ calls the name "list".
						ResourceName:      testContainerEnvs,
						ImportState:       true,
						ImportStateId:     "name=test-envs",
						ImportStateVerify: true,
					},
				},
			})
		})
	}
}

func testAccContainerEnvsConfig(comment string, disabled bool) string {
	return providerConfig + `
resource "routeros_container_envs" "test" {
	name     = "test-envs"
	key      = "TZ"
	value    = "UTC"
	comment  = "` + comment + `"
	disabled = ` + map[bool]string{true: "true", false: "false"}[disabled] + `
}
`
}
