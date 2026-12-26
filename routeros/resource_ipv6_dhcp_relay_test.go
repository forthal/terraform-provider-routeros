package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// An empty list is a relay that adds no option, also not the client_mac of a new one: the
// plan after each apply is empty. The probe only knows that it does not bring client_mac back.
func TestAccIpv6DhcpRelayNoOptions(t *testing.T) {
	const relay = "routeros_ipv6_dhcp_relay.test"
	config := func(options string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_interface_bridge" "test" {
  name = "t068-relay"
}

resource "routeros_ipv6_dhcp_relay_option" "test" {
  name  = "t068-relay"
  code  = 65001
  value = "0x0a"
}

resource "routeros_ipv6_dhcp_relay" "test" {
  name        = "t068-relay"
  interface   = routeros_interface_bridge.test.name
  dhcp_server = ["2001:db8::1"]
  disabled    = true
  %s
}
`, options)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/dhcp-relay", "routeros_ipv6_dhcp_relay"),
				Steps: []resource.TestStep{
					{
						Config: config("dhcp_options = []"),
						Check:  resource.TestCheckResourceAttr(relay, "dhcp_options.#", "0"),
					},
					{
						Config: config(`dhcp_options = ["client_mac", routeros_ipv6_dhcp_relay_option.test.name]`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(relay, "dhcp_options.#", "2"),
							resource.TestCheckTypeSetElemAttr(relay, "dhcp_options.*", "client_mac"),
						),
					},
					{
						Config: config("dhcp_options = []"),
						Check:  resource.TestCheckResourceAttr(relay, "dhcp_options.#", "0"),
					},
				},
			})
		})
	}
}
