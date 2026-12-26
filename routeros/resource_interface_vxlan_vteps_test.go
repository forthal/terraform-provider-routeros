package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceVxlanVteps = "routeros_interface_vxlan_vteps.test"

// RouterOS stores an IPv4 address in the form of IPv6 as the IPv4 address: no change in the next plan.
func TestAccInterfaceVxlanVtepsMappedAddress(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/vxlan/vteps", "routeros_interface_vxlan_vteps"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceVxlanVtepsConfig("::ffff:192.0.2.35"),
						Check:  testCheckRouterItemAttr(testInterfaceVxlanVteps, "/interface/vxlan/vteps", "remote-ip", "192.0.2.35"),
					},
				},
			})

		})
	}
}

func testAccInterfaceVxlanVtepsConfig(remote string) string {
	return fmt.Sprintf(`%v
resource "routeros_interface_vxlan" "test-2" {
  name = "vxlan2-test"
  vni  = 11
}

resource "routeros_interface_vxlan_vteps" "test" {
  interface = routeros_interface_vxlan.test-2.name
  remote_ip = %q
}
`, providerConfig, remote)
}
