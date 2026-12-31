package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// RouterOS takes the first entry that fits, so routeros_move_items has to put them in their order. They stay disabled.
func TestAccMplsMoveItems(t *testing.T) {
	for _, m := range []struct{ name, path, body string }{
		{"routeros_mpls_interface", "/mpls/interface", `interface = routeros_interface_bridge.test[count.index].name`},
		{"routeros_mpls_ldp_accept_filter", "/mpls/ldp/accept-filter", `prefix = "192.0.2.${count.index}/32"`},
		{"routeros_mpls_ldp_advertise_filter", "/mpls/ldp/advertise-filter", `prefix = "192.0.2.${count.index}/32"`},
	} {
		config := func(sequence string) string {
			return providerConfig + fmt.Sprintf(`
resource "routeros_interface_bridge" "test" {
  count = 3
  name  = "t-move-${count.index}"
}

resource "%[1]s" "test" {
  count    = 3
  comment  = "t-move-${count.index}"
  disabled = true
  %[2]s
}

resource "routeros_move_items" "test" {
  resource_name = "%[1]s"
  sequence      = [for i in [%[3]s] : %[1]s.test[i].id]
}
`, m.name, m.body, sequence)
		}
		for _, name := range testNames {
			t.Run(m.name+"/"+name, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(m.path, m.name),
					Steps: []resource.TestStep{
						{Config: config("2, 0, 1"), Check: testMoveItemsOrder(m.path, "t-move-2", "t-move-0", "t-move-1")},
						{Config: config("1, 2, 0"), Check: testMoveItemsOrder(m.path, "t-move-1", "t-move-2", "t-move-0")},
					},
				})
			})
		}
	}
}

// RouterOS refuses a VPLS with both numbers and one with neither, so a change from one to the other is one command.
func TestAccVplsOtherNumber(t *testing.T) {
	for _, m := range []struct{ name, path, body, one, other string }{
		{"routeros_interface_vpls", "/interface/vpls", `peer = "192.0.2.1"`, `vpls_id = "65001:1"`, `cisco_static_id = 4`},
		{"routeros_routing_bgp_vpls", "/routing/bgp/vpls", `rd = "65001:1"`, `site_id = 1`, `cisco_id = "192.0.2.1&65001:3"`},
	} {
		step := func(number string, action plancheck.ResourceActionType) resource.TestStep {
			attribute, value, _ := strings.Cut(number, " = ")
			return resource.TestStep{
				Config: providerConfig + fmt.Sprintf(`
resource "%s" "test" {
  name = "lifecycle"
  %s
  %s
}
`, m.name, m.body, number),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(m.name+".test", action),
				}},
				Check: resource.TestCheckResourceAttr(m.name+".test", attribute, strings.Trim(value, `"`)),
			}
		}
		for _, name := range testNames {
			t.Run(m.name+"/"+name, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(m.path, m.name),
					Steps: []resource.TestStep{step(m.one, plancheck.ResourceActionCreate), step(m.other, plancheck.ResourceActionUpdate),
						step(m.one, plancheck.ResourceActionUpdate)},
				})
			})
		}
	}
}
