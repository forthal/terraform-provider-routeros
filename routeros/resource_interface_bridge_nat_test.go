package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// RouterOS adds the length to a single IPv6 address, also after a `!`. The framework plans again after each step, and
// fails when that is not empty.
func TestAccBridgeNatSingleHosts(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			var steps []resource.TestStep
			for _, hosts := range [][2]string{
				{"2001:db8::1", "2001:db8::2"}, {"2001:DB8:0::1", "2001:db8::2/128"},
				{"!2001:db8::1", "!2001:db8::2"}, {"!2001:DB8:0::1/128", "!2001:DB8:0::2"},
				{"2001:DB8:1::/48", "!2001:DB8:2:0::/64"},
			} {
				steps = append(steps, resource.TestStep{Config: providerConfig + fmt.Sprintf(`
resource "routeros_interface_bridge_nat" "test" {
  chain        = "t068"
  action       = "accept"
  mac_protocol = "ipv6"
  src_address6 = %q
  dst_address6 = %q
  disabled     = true
}`, hosts[0], hosts[1])})
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bridge/nat", "routeros_interface_bridge_nat"),
				Steps:                    steps,
			})
		})
	}
}
