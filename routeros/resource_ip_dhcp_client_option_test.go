package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// RouterOS has a word for the number 60, vendor-class-id, and still reports the number: the
// plan after the apply is empty.
func TestAccIpDhcpClientOptionNumber(t *testing.T) {
	const address = "routeros_ip_dhcp_client_option.number"
	config := providerConfig + `
resource "routeros_ip_dhcp_client_option" "number" {
  name = "lifecycle-number"
  code = 60
}
`
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/dhcp-client/option", "routeros_ip_dhcp_client_option"),
				Steps: []resource.TestStep{
					{
						Config: config,
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(address),
							testCheckRouterItemAttr(address, "/ip/dhcp-client/option", "code", "60"),
						),
					},
					{Config: config, PlanOnly: true},
				},
			})
		})
	}
}
