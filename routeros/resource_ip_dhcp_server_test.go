package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpDhcpServerAddress = "routeros_ip_dhcp_server.test_dhcp"

func TestAccIpDhcpServerTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/dhcp-server", "routeros_ip_dhcp_server"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpDhcpServerConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpDhcpServerAddress),
							resource.TestCheckResourceAttr(testIpDhcpServerAddress, "interface", "bridge"),
							resource.TestCheckResourceAttr(testIpDhcpServerAddress, "add_dns_entries", "true"),
						),
					},
					{
						// RouterOS 7.25 takes ipv6_only_preferred; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccIpDhcpServerConfig(), "add_dns_entries = true",
							"add_dns_entries = true\n\tipv6_only_preferred = true", 1),
						Check: resource.TestCheckResourceAttr(testIpDhcpServerAddress, "ipv6_only_preferred", "true"),
					},
					{
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccIpDhcpServerConfig(), "add_dns_entries = true",
							"add_dns_entries = true\n\tipv6_only_preferred = false", 1),
						Check: resource.TestCheckResourceAttr(testIpDhcpServerAddress, "ipv6_only_preferred", "false"),
					},
				},
			})

		})
	}
}

func testAccIpDhcpServerConfig() string {
	return providerConfig + `
resource "routeros_ip_dhcp_server" "test_dhcp" {
	name	     = "test_dhcp_server"
	interface    = "bridge"
	disabled     = true
	address_pool = "dhcp"
	add_dns_entries = true
  }

`
}
