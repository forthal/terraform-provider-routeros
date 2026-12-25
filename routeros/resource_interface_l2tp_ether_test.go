package routeros

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceL2tpEther = "routeros_interface_l2tp_ether.test"

func TestAccInterfaceL2tpEtherTest_basic(t *testing.T) {
	const path = "/interface/l2tp-ether"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_l2tp_ether"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "192.0.2.1"
disabled = true
mac_address = "02:00:00:00:00:ab"
l2tp_proto_version = "l2tpv3-ip"
circuit_id = "t028-circuit"
cookie_length = "4-bytes"
digest_hash = "sha1"
use_l2_specific_sublayer = true
mtu = "1400"
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceL2tpEther),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "192.0.2.1"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "mac-address", "02:00:00:00:00:AB"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "l2tp-proto-version", "l2tpv3-ip"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "circuit-id", "t028-circuit"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "cookie-length", "4-bytes"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "digest-hash", "sha1"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "use-l2-specific-sublayer", "true"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "mtu", "1400"),
						),
					},
					{
						ResourceName:      testInterfaceL2tpEther,
						ImportState:       true,
						ImportStateId:     "t028",
						ImportStateVerify: true,
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "192.0.2.2"
l2tp_proto_version = "l2tpv3-udp"
cookie_length = "0"
digest_hash = "none"
allow_fast_path = false
use_ipsec = true
ipsec_secret = "t028-secret"
use_l2_specific_sublayer = false
mtu = "auto"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "192.0.2.2"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "l2tp-proto-version", "l2tpv3-udp"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "cookie-length", "0"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "digest-hash", "none"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "use-ipsec", "true"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "ipsec-secret", "t028-secret"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "use-l2-specific-sublayer", "false"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "circuit-id", "t028-circuit"),
						),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`use_ipsec = false
allow_fast_path = true`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "use-ipsec", "false"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "allow-fast-path", "true"),
						),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "2001:DB8:0::2@main"`),
						Check:  testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "2001:db8::2"),
					},
					{
						// RouterOS would keep the address, and then the name: the interface is replaced.
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "t028.test"
circuit_id = "t028-circuit"`),
						Check: testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "t028.test"),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "192.0.2.1"
circuit_id = "t028-circuit"`),
						Check: testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "192.0.2.1"),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "0.0.0.0"
circuit_id = "t028-circuit"`),
						Check: testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "0.0.0.0"),
					},
				},
			})
		})
	}
}

func TestAccInterfaceL2tpEtherTest_unmanaged(t *testing.T) {
	const path = "/interface/l2tp-ether"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_l2tp_ether"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceL2tpEtherConfig(`unmanaged_mode = true
connect_to = "192.0.2.1"
local_address = "192.0.2.2"
circuit_id = "t028-circuit"
disabled = true
local_session_id = 11
local_tunnel_id = 12
remote_session_id = 21
remote_tunnel_id = 22
send_cookie = "0011aabb"
peer_cookie = "00112233aabbccdd"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceL2tpEther, "unmanaged", "true"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "local-address", "192.0.2.2"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "local-session-id", "11"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "local-tunnel-id", "12"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "remote-session-id", "21"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "remote-tunnel-id", "22"),
						),
					},
					{
						ResourceName:      testInterfaceL2tpEther,
						ImportState:       true,
						ImportStateId:     "name=t028",
						ImportStateVerify: true,
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`local_session_id = 13
send_cookie = "0011aacc"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "local-session-id", "13"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "local-tunnel-id", "12"),
						),
					},
				},
			})
		})
	}
}

// An interface that waits for connections, for which RouterOS wants a circuit ID.
func TestAccInterfaceL2tpEtherTest_incoming(t *testing.T) {
	const path = "/interface/l2tp-ether"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_l2tp_ether"),
				Steps: []resource.TestStep{
					{
						Config:      testAccInterfaceL2tpEtherConfig(`connect_to = "0.0.0.0"`),
						ExpectError: regexp.MustCompile("circuit ID cannot be an empty value"),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "0.0.0.0"
circuit_id = "t028-circuit"
disabled = false`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceL2tpEther),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "0.0.0.0"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "disabled", "false"),
						),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "0.0.0.0"
circuit_id = "t028-circuit"
disabled = false
mtu = "1400"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "0.0.0.0"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "mtu", "1400"),
						),
					},
				},
			})
		})
	}
}

// RouterOS refuses set mtu=1400 alone while there is no circuit ID: the update
// has to send connect-to along, also when the configuration leaves it out.
func TestAccInterfaceL2tpEtherTest_noCircuit(t *testing.T) {
	const path = "/interface/l2tp-ether"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_l2tp_ether"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "192.0.2.1"
disabled = true`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceL2tpEther),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "192.0.2.1"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "circuit-id", ""),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "disabled", "true"),
						),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`connect_to = "192.0.2.1"
disabled = true
mtu = "1400"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "192.0.2.1"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "mtu", "1400"),
						),
					},
					{
						Config: testAccInterfaceL2tpEtherConfig(`mtu = "1420"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "connect-to", "192.0.2.1"),
							testCheckRouterItemAttr(testInterfaceL2tpEther, path, "mtu", "1420"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceL2tpEtherConfig(attributes string) string {
	return providerConfig + `
resource "routeros_interface_l2tp_ether" "test" {
name = "t028"
` + attributes + `
}
`
}
