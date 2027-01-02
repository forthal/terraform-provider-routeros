package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpv6NdPrefix = "routeros_ipv6_nd_prefix.test"

func TestAccIpv6NdPrefixTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/nd/prefix", "routeros_ipv6_nd_prefix"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpv6NdPrefixConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpv6NdPrefix),
							resource.TestCheckResourceAttr(testIpv6NdPrefix, "interface", "ether1"),
							resource.TestCheckResourceAttr(testIpv6NdPrefix, "prefix", "fd55::/64"),
							resource.TestCheckResourceAttr(testIpv6NdPrefix, "preferred_lifetime", "1w"),
						),
					},
					{
						// RouterOS takes it only with a prefix whose first 48 bits are zero.
						Config: strings.NewReplacer("fd55::/64", "0:0:0:1::/64", "interface ", "six_to_four_interface = \"ether2\"\n  interface ").
							Replace(testAccIpv6NdPrefixConfig()),
						Check: testCheckRouterItemAttr(testIpv6NdPrefix, "/ipv6/nd/prefix", "6to4-interface", "ether2"),
					},
				},
			})

		})
	}
}

func testAccIpv6NdPrefixConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_ipv6_nd_prefix" "test" {
  prefix             = "fd55::/64"
  interface          = "ether1"
  preferred_lifetime = "6d24h"
}
`, providerConfig)
}
