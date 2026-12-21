package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testOpenVPNServer = "routeros_ovpn_server.server"
const testInterfaceOpenVPNServer = "routeros_interface_ovpn_server.user1"

func TestAccOpenVPNServerTest_basic(t *testing.T) {

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccOpenVPNServerConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testOpenVPNServer),
							testResourcePrimaryInstanceId(testInterfaceOpenVPNServer),
							resource.TestCheckResourceAttr(testOpenVPNServer, "id", "interface.ovpn-server.server"),
							resource.TestCheckResourceAttr(testOpenVPNServer, "comment", "t027"),
							resource.TestCheckResourceAttr(testInterfaceOpenVPNServer, "name", "ovpn-in1"),
							resource.TestCheckResourceAttr(testInterfaceOpenVPNServer, "user", "user1"),
						),
					},
					{
						// A new name renames the server instead of adding one.
						Config: strings.Replace(testAccOpenVPNServerConfig(), "enabled          = false",
							"enabled          = false\n\t\tname             = \"ovpn-renamed\"", 1),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testOpenVPNServer, "name", "ovpn-renamed"),
							testCheckOpenVPNServerCount(1),
						),
					},
					{
						// Back to the default name: destroy leaves the server on the router.
						Config: strings.Replace(testAccOpenVPNServerConfig(), "enabled          = false",
							"enabled          = false\n\t\tname             = \"ovpn-server1\"", 1),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testOpenVPNServer, "name", "ovpn-server1"),
							testCheckOpenVPNServerCount(1),
						),
					},
				},
			})

		})
	}
}

// Complex test for OpenVPN server resources.
func testAccOpenVPNServerConfig() string {
	return providerConfig + `
	resource "routeros_system_certificate" "ovpn_ca" {
		name        = "OpenVPN-Root-CA"
		common_name = "OpenVPN Root CA"
		key_size    = "prime256v1"
		key_usage   = ["key-cert-sign", "crl-sign"]
		trusted     = true
		sign {
		}
	  }
	  
	  resource "routeros_system_certificate" "ovpn_server_crt" {
		name        = "OpenVPN-Server-Certificate"
		common_name = "Mikrotik OpenVPN"
		key_size    = "prime256v1"
		key_usage   = ["digital-signature", "key-encipherment", "tls-server"]
		sign {
		  ca = routeros_system_certificate.ovpn_ca.name
		}
	  }
	  
	  resource "routeros_ovpn_server" "server" {
		comment = "t027"
		enabled          = false
		certificate      = routeros_system_certificate.ovpn_server_crt.name
		auth             = ["sha256", "sha512"]
		redirect_gateway = ["def1", "ipv6"]
		tls_version      = "only-1.2"
	  }
	  
	  # The resource should be created only after the OpenVPN server is enabled!
      resource "routeros_interface_ovpn_server" "user1" {
        name       = "ovpn-in1"
        user       = "user1"
        depends_on = [routeros_ovpn_server.server]
      }
`
}

// testCheckOpenVPNServerCount checks how many OVPN servers the router has.
func testCheckOpenVPNServerCount(want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		items, err := ReadItems(nil, "/interface/ovpn-server/server", testAccProvider.Meta().(Client))
		if err != nil {
			return err
		}
		if len(*items) != want {
			return fmt.Errorf("the router has %d OVPN servers, want %d: %v", len(*items), want, *items)
		}
		return nil
	}
}
