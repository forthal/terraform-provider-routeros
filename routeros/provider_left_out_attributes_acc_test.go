package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Values that are left out after they were set stay on the router, without a
// change in the plan: RouterOS takes no empty lease time.
func TestAccLeaseTimeLeftOut(t *testing.T) {
	config := func(lease, bootp string) string {
		return fmt.Sprintf(`%s
resource "routeros_interface_bridge" "t049" {
  name = "t049l"
}

resource "routeros_ip_dhcp_server" "t049" {
  name      = "t049l"
  interface = routeros_interface_bridge.t049.name
  disabled  = true
  %s
}

resource "routeros_ip_dhcp_server_lease" "t049" {
  address     = "192.0.2.49"
  mac_address = "02:00:00:00:04:0a"
  %s
}

resource "routeros_queue_type" "t049" {
  name = "t049l"
  kind = "fq-codel"
}
`, providerConfig, bootp, lease)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/dhcp-server/lease", "routeros_ip_dhcp_server_lease"),
				Steps: []resource.TestStep{
					{Config: config(`lease_time = "90"`, `bootp_lease_time = "1h"`)},
					{
						Config: config("", ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: testCheckRouterItemValues("routeros_ip_dhcp_server_lease.t049", "/ip/dhcp-server/lease",
							"lease-time", "1m30s"),
					},
				},
			})
		})
	}
}
