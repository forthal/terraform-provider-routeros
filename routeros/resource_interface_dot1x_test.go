package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceDot1xServer = "routeros_interface_dot1x_server.test"

// RouterOS 7.24 renamed reauth-timeout to reauth-period: reauth_timeout is
// written and read back as reauth-period, without a diff.
func TestAccInterfaceDot1xServerTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/dot1x/server", "routeros_interface_dot1x_server"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceDot1xServerConfig("1h"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceDot1xServer),
							resource.TestCheckResourceAttr(testInterfaceDot1xServer, "interface", "ether2"),
							resource.TestCheckResourceAttr(testInterfaceDot1xServer, "reauth_timeout", "1h"),
						),
					},
					{
						Config: testAccInterfaceDot1xServerConfig("2h"),
						Check:  resource.TestCheckResourceAttr(testInterfaceDot1xServer, "reauth_timeout", "2h"),
					},
				},
			})
		})
	}
}

func testAccInterfaceDot1xServerConfig(reauth string) string {
	return providerConfig + `
resource "routeros_interface_dot1x_server" "test" {
	interface      = "ether2"
	reauth_timeout = "` + reauth + `"
}
`
}
