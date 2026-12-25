package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testPppoeServer = "routeros_pppoe_server.test"

func TestAccPppoeServerTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/pppoe-server/server", "routeros_pppoe_server"),
				Steps: []resource.TestStep{
					{
						Config: testAccPppoeServerConfig(name, "service1", "10", "2", "disabled"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testPppoeServer),
							resource.TestCheckResourceAttr(testPppoeServer, "interface", "pppoe-"+name),
							resource.TestCheckResourceAttr(testPppoeServer, "service_name", "service1"),
							resource.TestCheckResourceAttr(testPppoeServer, "max_sessions", "10"),
							resource.TestCheckResourceAttr(testPppoeServer, "one_session_per_host", "true"),
							resource.TestCheckResourceAttr(testPppoeServer, "authentication.#", "2"),
							testCheckSet(testPppoeServer, "pppoe_over_vlan_range", "100-110", "120"),
							resource.TestCheckResourceAttr(testPppoeServer, "keepalive_timeout", "disabled"),
						),
					},
					{
						Config: testAccPppoeServerConfig(name, "service2", "unlimited", "0", "30"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testPppoeServer, "service_name", "service2"),
							resource.TestCheckResourceAttr(testPppoeServer, "max_sessions", "unlimited"),
						),
					},
				},
			})
		})
	}
}

func testAccPppoeServerConfig(name, service, maxSessions, padoDelay, keepalive string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_bridge" "pppoe" {
  name = "pppoe-%v"
}

resource "routeros_pppoe_server" "test" {
  interface             = routeros_interface_bridge.pppoe.name
  service_name          = %q
  max_sessions          = %q
  pado_delay            = %q
  keepalive_timeout     = %q
  one_session_per_host  = true
  authentication        = ["chap", "mschap2"]
  pppoe_over_vlan_range = ["100-110", "120"]
  disabled              = true
}
`, providerConfig, name, service, maxSessions, padoDelay, keepalive)
}
