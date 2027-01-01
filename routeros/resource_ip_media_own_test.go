package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// RouterOS refuses both at once, so a change from one to the other has to clear the first in the same write.
func TestAccIpMediaAllowed(t *testing.T) {
	step := func(line, ip, hostname string) resource.TestStep {
		return resource.TestStep{
			Config: providerConfig + `
resource "routeros_interface_bridge" "test" {
  name = "lifecycle-1"
}
resource "routeros_ip_media" "test" {
  interface = routeros_interface_bridge.test.name
  path      = "lifecycle-1"
  ` + line + `
}
`,
			Check: resource.ComposeTestCheckFunc(
				testCheckRouterItemAttr("routeros_ip_media.test", "/ip/media", "allowed-ip", ip),
				testCheckRouterItemAttr("routeros_ip_media.test", "/ip/media", "allowed-hostname", hostname),
			),
		}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testWithUsed(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/media", "routeros_ip_media"),
				Steps: []resource.TestStep{
					step(`allowed_ip = "192.0.2.1"`, "192.0.2.1", ""),
					step(`allowed_hostname = "player"`, "0.0.0.0", "player"),
					step(`allowed_ip = "192.0.2.2"`, "192.0.2.2", ""),
				},
			})
		})
	}
}
