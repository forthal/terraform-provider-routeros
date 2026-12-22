package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Attributes that may be left out: RouterOS picks the value, and the plan
// after the apply is empty.
func TestAccComputedAttributes(t *testing.T) {
	const config = `
resource "routeros_interface_wireguard" "t049" {
  name = "t049c"
}

resource "routeros_routing_table" "t049" {
  fib     = false
  comment = "%s"
}

resource "routeros_system_logging" "t049" {
  disabled = true
  topics   = ["ntp"]
  prefix   = "%[1]s"
}

resource "routeros_tool_graphing_queue" "t049" {
  disabled = true
  comment  = "%[1]s"
}
`
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/interface/wireguard", "routeros_interface_wireguard"),
				Steps: []resource.TestStep{
					{
						Config: providerConfig + fmt.Sprintf(config, "t049"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttrSet("routeros_interface_wireguard.t049", "listen_port"),
							resource.TestCheckResourceAttrSet("routeros_routing_table.t049", "name"),
							resource.TestCheckResourceAttr("routeros_system_logging.t049", "action", "memory"),
							resource.TestCheckResourceAttr("routeros_tool_graphing_queue.t049", "simple_queue", "all"),
						),
					},
					// A change of another attribute keeps them.
					{Config: providerConfig + fmt.Sprintf(config, "t049 changed")},
				},
			})
		})
	}
}
