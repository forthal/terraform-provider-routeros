package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceWireguardAddress = "routeros_interface_wireguard.test_wg_interface"

func TestAccInterfaceWireguardTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wireguard", "routeros_interface_wireguard"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceWireguardConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceWireguardAddress),
							resource.TestCheckResourceAttr(testInterfaceWireguardAddress, "listen_port", "13231"),
						),
					},
					{
						// The end of the line, as file() reads it, is no part of the key.
						Config: strings.Replace(testAccInterfaceWireguardConfig(), "\tlisten_port", "\tprivate_key = \""+testKey256+"\\n\"\n\tlisten_port", 1),
						Check:  testCheckRouterItemAttr(testInterfaceWireguardAddress, "/interface/wireguard", "private-key", testKey256),
					},
					{
						Config:   strings.Replace(testAccInterfaceWireguardConfig(), "\tlisten_port", "\tprivate_key = \""+testKey256+"\"\n\tlisten_port", 1),
						PlanOnly: true,
					},
					{
						Config: testAccInterfaceWireguardVrfConfig("routeros_ip_vrf.test_wg_vrf.name"),
						Check:  resource.TestCheckResourceAttr(testInterfaceWireguardAddress, "vrf", "test_wg_vrf"),
					},
					{
						// RouterOS does not report vrf = main; the plan must stay empty.
						Config: testAccInterfaceWireguardVrfConfig(`"main"`),
						Check:  resource.TestCheckResourceAttr(testInterfaceWireguardAddress, "vrf", "main"),
					},
				},
			})

		})
	}
}

func testAccInterfaceWireguardConfig() string {
	return providerConfig + `

resource "routeros_interface_wireguard" "test_wg_interface" {
	name   		= "test_wg_interface"
	listen_port = "13231"
  }

`
}

func testAccInterfaceWireguardVrfConfig(vrf string) string {
	return providerConfig + `
resource "routeros_interface_bridge" "test_wg_vrf" {
  name = "test_wg_vrf_br"
}

resource "routeros_ip_vrf" "test_wg_vrf" {
  name       = "test_wg_vrf"
  interfaces = [routeros_interface_bridge.test_wg_vrf.name]
}

resource "routeros_interface_wireguard" "test_wg_interface" {
  name        = "test_wg_interface"
  listen_port = "13231"
  vrf         = ` + vrf + `
}
`
}
