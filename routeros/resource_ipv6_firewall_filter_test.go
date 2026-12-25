package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIPv6FirewallFilterAddress = "routeros_ipv6_firewall_filter.rule"

func TestAccIPv6FirewallFilterTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/firewall/filter", "routeros_ipv6_firewall_filter"),
				Steps: []resource.TestStep{
					{
						Config: testAccIPv6FirewallFilterConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIPv6FirewallFilterAddress),
							resource.TestCheckResourceAttr(testIPv6FirewallFilterAddress, "action", "drop"),
						),
					},
				},
			})

		})
	}
}

func testAccIPv6FirewallFilterConfig() string {
	return providerConfig + `

resource "routeros_ipv6_firewall_filter" "rule" {
	// add action=drop chain=forward comment="" hop-limit= protocol=icmpv6
	action 		= "drop"
	chain   	= "forward"
	comment 	= "Check drop hop-limit=1 + ipv6 multicast"
	src_address = "ff00::/8"
	hop_limit	= "equal:1"
	protocol 	= "icmpv6"
  }

`
}

func TestAccIPv6FirewallFilterTest_placeBeforeAddressList(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/firewall/filter", "routeros_ipv6_firewall_filter"),
				Steps: []resource.TestStep{
					{
						Config: testAccIPv6FirewallFilterPlaceBeforeConfig("v1"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("routeros_ipv6_firewall_filter.list", "address_list", "t022-list"),
							resource.TestCheckResourceAttr("routeros_ipv6_firewall_filter.list", "comment", "v1"),
						),
					},
					{
						// RouterOS takes place-before only when a rule is added.
						Config: testAccIPv6FirewallFilterPlaceBeforeConfig("v2"),
						Check:  resource.TestCheckResourceAttr("routeros_ipv6_firewall_filter.list", "comment", "v2"),
					},
				},
			})
		})
	}
}

func testAccIPv6FirewallFilterPlaceBeforeConfig(comment string) string {
	return providerConfig + `
resource "routeros_ipv6_firewall_filter" "first" {
	action  = "accept"
	chain   = "forward"
	comment = "first"
}

resource "routeros_ipv6_firewall_filter" "list" {
	action               = "add-src-to-address-list"
	chain                = "forward"
	address_list         = "t022-list"
	address_list_timeout = "1m"
	place_before         = routeros_ipv6_firewall_filter.first.id
	comment              = "` + comment + `"
}
`
}
