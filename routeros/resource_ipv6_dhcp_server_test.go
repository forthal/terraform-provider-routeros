package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpv6DhcpServer = "routeros_ipv6_dhcp_server.test"

func TestAccIpv6DhcpServerTest_basic(t *testing.T) {

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/dhcp-server", "routeros_ipv6_dhcp_server"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpv6DhcpServerConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpv6DhcpServer),
							resource.TestCheckResourceAttr(testIpv6DhcpServer, "address_pool", "test-pool-0"),
							resource.TestCheckResourceAttr(testIpv6DhcpServer, "prefix_pool", "test-pool-1"),
							resource.TestCheckResourceAttr(testIpv6DhcpServer, "interface", "bridge"),
							resource.TestCheckResourceAttr(testIpv6DhcpServer, "lease_time", "1m"),
							resource.TestCheckResourceAttr(testIpv6DhcpServer, "name", "test-dhcpv6"),
							resource.TestCheckResourceAttr(testIpv6DhcpServer, "preference", "128"),
						),
					},
					{
						// RouterOS 7.25 takes add_dns_entries; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccIpv6DhcpServerConfig(), "preference    = 128",
							"preference    = 128\n  add_dns_entries = true", 1),
						Check: resource.TestCheckResourceAttr(testIpv6DhcpServer, "add_dns_entries", "true"),
					},
					{
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccIpv6DhcpServerConfig(), "preference    = 128",
							"preference    = 128\n  add_dns_entries = false", 1),
						// RouterOS does not report the default, false.
						Check: testCheckRouterItemAttr(testIpv6DhcpServer, "/ipv6/dhcp-server", "add-dns-entries", ""),
					},
				},
			})

		})
	}
}

func testAccIpv6DhcpServerConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_ipv6_pool" "pool-0" {
  name          = "test-pool-0"
  prefix        = "2001:db8:40::/65"
  prefix_length = 128
}

resource "routeros_ipv6_pool" "pool-1" {
  name          = "test-pool-1"
  prefix        = "2001:db8:12::/65"
  prefix_length = 128
}

resource "routeros_ipv6_dhcp_server" "test" {
  address_pool  = routeros_ipv6_pool.pool-0.name
  prefix_pool   = routeros_ipv6_pool.pool-1.name
  address_lists = ["test-list-0", "test-list-1"]
  interface     = "bridge"
  lease_time    = "1m"
  name          = "test-dhcpv6"
  preference    = 128
}
`, providerConfig)
}
