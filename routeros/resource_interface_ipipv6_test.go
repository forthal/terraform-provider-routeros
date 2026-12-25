package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceIpipv6 = "routeros_interface_ipipv6.test"

func TestAccInterfaceIpipv6Test_basic(t *testing.T) {
	const path = "/interface/ipipv6"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_ipipv6"),
				Steps: []resource.TestStep{
					{
						// Only what RouterOS requires.
						Config: testAccInterfaceIpipv6Config(`remote_address = "2001:db8::1"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceIpipv6),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "name", "t028"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "remote-address", "2001:db8::1"),
						),
					},
					{
						Config: testAccInterfaceIpipv6Config(`local_address = "2001:db8::2"
remote_address = "2001:db8::3"
clamp_tcp_mss = false
dont_fragment = "inherit"
dscp = "10"
keepalive = "20s,5"
mtu = "1400"
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "local-address", "2001:db8::2"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "remote-address", "2001:db8::3"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "clamp-tcp-mss", "false"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "dont-fragment", "inherit"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "dscp", "10"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "keepalive", "20s,5"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "mtu", "1400"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "comment", "t028"),
						),
					},
					{
						ResourceName:      testInterfaceIpipv6,
						ImportState:       true,
						ImportStateId:     "t028",
						ImportStateVerify: true,
						// RouterOS changes it a moment after mtu, the next refresh reads it.
						ImportStateVerifyIgnore: []string{"actual_mtu"},
					},
					{
						// The same values written differently, and what is left out, show no change.
						Config: testAccInterfaceIpipv6Config(`remote_address = "2001:DB8:0::3@main"
local_address = "2001:DB8:0::2"
keepalive = "20,5"
comment = "t028"`),
						PlanOnly: true,
					},
					{
						// RouterOS keeps the number of probes, and reports "::" as an empty address.
						Config: testAccInterfaceIpipv6Config(`remote_address = "::"
keepalive = "10s"
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "remote-address", ""),
							resource.TestCheckResourceAttr(testInterfaceIpipv6, "remote_address", "::"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "keepalive", "10s,5"),
						),
					},
					{
						// An update of the comment leaves the address alone, also with a VRF.
						Config: testAccInterfaceIpipv6Config(`remote_address = "::"
comment = "t028 other"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "remote-address", ""),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "comment", "t028 other"),
						),
					},
					{
						Config: testAccInterfaceIpipv6Config(`remote_address = "::@${routeros_ip_vrf.test.name}"
comment = "t028 other"`),
						Check: testCheckRouterItemAttr(testInterfaceIpipv6, path, "remote-address", "@t028-vrf"),
					},
					{
						Config: testAccInterfaceIpipv6Config(`remote_address = "::@${routeros_ip_vrf.test.name}"
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "remote-address", "@t028-vrf"),
							resource.TestCheckResourceAttr(testInterfaceIpipv6, "remote_address", "::@t028-vrf"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "comment", "t028"),
						),
					},
					{
						ResourceName:      testInterfaceIpipv6,
						ImportState:       true,
						ImportStateId:     "t028",
						ImportStateVerify: true,
						// It follows mtu a moment later.
						ImportStateVerifyIgnore: []string{"actual_mtu"},
					},
					{
						Config: testAccInterfaceIpipv6Config(`remote_address = "2001:db8::3"
dscp = "inherit"
keepalive = ""
mtu = "auto"
ipsec_secret = "t028-secret"
disabled = true`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "dscp", "inherit"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "keepalive", ""),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "mtu", "auto"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "ipsec-secret", "t028-secret"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "disabled", "true"),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "local-address", "2001:db8::2"),
						),
					},
				},
			})
		})
	}
}

// A new tunnel to a peer that does not answer the probes, as Linux.
func TestAccInterfaceIpipv6Test_noKeepalive(t *testing.T) {
	const path = "/interface/ipipv6"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_ipipv6"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceIpipv6Config(`remote_address = "2001:db8::1"
keepalive = ""`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceIpipv6),
							testCheckRouterItemAttr(testInterfaceIpipv6, path, "keepalive", ""),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceIpipv6Config(attributes string) string {
	return providerConfig + `
resource "routeros_ip_vrf" "test" {
  name       = "t028-vrf"
  interfaces = ["none"]
}

resource "routeros_interface_ipipv6" "test" {
name = "t028"
` + attributes + `
}
`
}
