package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIPv6DhcpClient = "routeros_ipv6_dhcp_client.client"

func TestAccIPv6DhcpClient_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/dhcp-client", "routeros_ipv6_dhcp_client"),
				Steps: []resource.TestStep{
					{
						Config: testAccIPv6DhcpClientConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIPv6DhcpClient),
							resource.TestCheckResourceAttr(testIPv6DhcpClient, "interface", "ether1"),
							resource.TestCheckResourceAttr(testIPv6DhcpClient, "pool_name", "inet-provider-pool"),
							resource.TestCheckResourceAttr(testIPv6DhcpClient, "request.0", "prefix"),
							resource.TestCheckResourceAttr(testIPv6DhcpClient, "prefix_hint", "::/60"),
						),
					},
					{
						// RouterOS takes the two in either order and reads back one order.
						Config: strings.Replace(testAccIPv6DhcpClientConfig(), `["prefix"]`, `["prefix", "address"]`, 1),
						Check: resource.ComposeTestCheckFunc(
							testCheckSet(testIPv6DhcpClient, "request", "address", "prefix"),
							testCheckRouterItemValues(testIPv6DhcpClient, "/ipv6/dhcp-client", "request", "address", "prefix"),
						),
					},
					{
						// RouterOS reports the DUID without the 0x prefix; the plan must stay empty.
						Config: strings.Replace(testAccIPv6DhcpClientConfig(), `prefix_hint        = "::/60"`,
							`prefix_hint        = "::/60"
  custom_duid        = "0x0003000102aabbccddee"`, 1),
						Check: resource.TestCheckResourceAttrWith(testIPv6DhcpClient, "custom_duid", func(v string) error {
							if strings.TrimPrefix(strings.ToLower(v), "0x") != "0003000102aabbccddee" {
								return fmt.Errorf("custom_duid = %q", v)
							}
							return nil
						}),
					},
					{
						// Leaving the attribute out does not change it on the router.
						Config: testAccIPv6DhcpClientConfig(),
						Check:  testCheckRouterItemAttr(testIPv6DhcpClient, "/ipv6/dhcp-client", "custom-duid", "0003000102AABBCCDDEE"),
					},
					{
						Config: strings.Replace(testAccIPv6DhcpClientConfig(), `prefix_hint        = "::/60"`,
							`prefix_hint        = "::/60"
  custom_duid        = ""`, 1),
						Check: testCheckRouterItemAttr(testIPv6DhcpClient, "/ipv6/dhcp-client", "custom-duid", ""),
					},
				},
			})
		})
	}
}

func testAccIPv6DhcpClientConfig() string {
	return providerConfig + `

resource "routeros_ipv6_dhcp_client" "client" {	
  request            = ["prefix"]
  pool_name          = "inet-provider-pool"
  pool_prefix_length = 64
  interface          = "ether1"
  prefix_hint        = "::/60"
}

`
}
