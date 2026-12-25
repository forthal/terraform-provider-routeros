package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpArp = "routeros_ip_arp.test"

func TestAccIpArpTest_basic(t *testing.T) {
	const path = "/ip/arp"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/arp", "routeros_ip_arp"),
				Steps: []resource.TestStep{
					{
						// Only what RouterOS requires.
						Config: testAccIpArpConfig("address = \"192.0.2.10\"\ninterface = \"ether2\""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpArp),
							resource.TestCheckResourceAttr(testIpArp, "address", "192.0.2.10"),
							resource.TestCheckResourceAttr(testIpArp, "interface", "ether2"),
							resource.TestCheckResourceAttr(testIpArp, "dynamic", "false"),
							resource.TestCheckResourceAttr(testIpArp, "vrf", "main"),
						),
					},
					{
						Config: testAccIpArpConfig(`address = "192.0.2.11"
interface = "ether3"
mac_address = "02:00:00:00:00:AB"
published = true
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testIpArp, path, "address", "192.0.2.11"),
							testCheckRouterItemAttr(testIpArp, path, "interface", "ether3"),
							testCheckRouterItemAttr(testIpArp, path, "mac-address", "02:00:00:00:00:AB"),
							testCheckRouterItemAttr(testIpArp, path, "published", "true"),
							testCheckRouterItemAttr(testIpArp, path, "comment", "t028"),
						),
					},
					{
						ResourceName:      testIpArp,
						ImportState:       true,
						ImportStateId:     "address=192.0.2.11",
						ImportStateVerify: true,
					},
					{
						// RouterOS writes the MAC address in upper case, which must not show as a change.
						Config: testAccIpArpConfig(`address = "192.0.2.11"
interface = "ether3"
mac_address = "02:00:00:00:00:cd"
published = false
disabled = true`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testIpArp, path, "mac-address", "02:00:00:00:00:CD"),
							testCheckRouterItemAttr(testIpArp, path, "published", "false"),
							testCheckRouterItemAttr(testIpArp, path, "disabled", "true"),
						),
					},
				},
			})
		})
	}
}

func testAccIpArpConfig(attributes string) string {
	return providerConfig + `
resource "routeros_ip_arp" "test" {
` + attributes + `
}
`
}
