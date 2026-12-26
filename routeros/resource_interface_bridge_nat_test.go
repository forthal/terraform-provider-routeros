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
				{"2001:db8:1::77/64", "!2001:db8:2::77/64"},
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

// RouterOS shows the length for a netmask, and keeps an ARP address in its network as it is.
func TestAccBridgeFirewallNetmask(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			for _, menu := range []string{"filter", "nat"} {
				var steps []resource.TestStep
				for _, v := range []string{
					"mac_protocol = \"ip\"\n  src_address = \"192.0.2.0/255.255.255.0\"\n  dst_address = \"!192.0.2.0/255.255.255.0\"",
					"mac_protocol = \"ip\"\n  src_address = \"192.0.2.0/24\"\n  dst_address = \"!192.0.2.1/32\"",
					"mac_protocol = \"arp\"\n  arp_src_address = \"192.0.2.77/255.255.255.0\"",
					"mac_protocol = \"arp\"\n  arp_src_address = \"!192.0.2.77/24\"",
				} {
					steps = append(steps, resource.TestStep{Config: providerConfig + fmt.Sprintf(`
resource "routeros_interface_bridge_%s" "test" {
  chain    = "t068"
  action   = "accept"
  disabled = true
  %s
}`, menu, v)})
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy("/interface/bridge/"+menu, "routeros_interface_bridge_"+menu),
					Steps:                    steps,
				})
			}
		})
	}
}
