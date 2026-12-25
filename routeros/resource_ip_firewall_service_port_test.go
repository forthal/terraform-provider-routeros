package routeros

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpFirewallServicePort = "routeros_ip_firewall_service_port.test"

func TestAccIpFirewallServicePortTest_basic(t *testing.T) {
	const path = "/ip/firewall/service-port"
	testRestoreItem(t, path, []string{"name=sip"}, "disabled", "ports", "sip-direct-media", "sip-timeout")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccIpFirewallServicePortConfig("sip", `ports = [5062, 5060]
sip_direct_media = false
sip_timeout = "30m"
disabled = true`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIpFirewallServicePort, "id", "sip"),
							testCheckRouterItemList(testIpFirewallServicePort, path, "ports", []string{"5060", "5062"}, false),
							testCheckRouterItemAttr(testIpFirewallServicePort, path, "sip-direct-media", "false"),
							testCheckRouterItemAttr(testIpFirewallServicePort, path, "sip-timeout", "30m"),
							testCheckRouterItemAttr(testIpFirewallServicePort, path, "disabled", "true"),
						),
					},
					{
						ResourceName:      testIpFirewallServicePort,
						ImportState:       true,
						ImportStateId:     "sip",
						ImportStateVerify: true,
					},
					{
						ResourceName:      testIpFirewallServicePort,
						ImportState:       true,
						ImportStateId:     "sip-timeout=30m",
						ImportStateVerify: true,
					},
					{
						// Neither the order, nor a port given twice, nor the way to write the time is a change.
						Config: testAccIpFirewallServicePortConfig("sip", `ports = [5060, 5062, 5060]
sip_timeout = "1800s"`),
						PlanOnly: true,
					},
					{
						// Left out: unchanged on the router.
						Config: testAccIpFirewallServicePortConfig("sip", `disabled = false`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testIpFirewallServicePort, path, "disabled", "false"),
							testCheckRouterItemList(testIpFirewallServicePort, path, "ports", []string{"5060", "5062"}, false),
						),
					},
					{
						Config: testAccIpFirewallServicePortConfig("sip", `ports = []`),
						Check:  testCheckRouterItemNoValue(testIpFirewallServicePort, path, "ports", false),
					},
					{
						Config:      testAccIpFirewallServicePortConfig("t028", ""),
						ExpectError: regexp.MustCompile(`no /ip/firewall/service-port item with the name "t028"`),
					},
				},
			})
		})
	}
}

func testAccIpFirewallServicePortConfig(name, attributes string) string {
	return providerConfig + `
resource "routeros_ip_firewall_service_port" "test" {
name = "` + name + `"
` + attributes + `
}
`
}
