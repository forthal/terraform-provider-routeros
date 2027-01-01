package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const testIpNeighborDiscoverySettings = "routeros_ip_neighbor_discovery_settings.test"

func TestAccIpNeighborDiscoverySettingsTest_noProtocol(t *testing.T) {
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
						Config: testAccIpNeighborDiscoverySettingsConfig("static", "1", "rx-only", `[]`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpNeighborDiscoverySettings),
							resource.TestCheckResourceAttr(testIpNeighborDiscoverySettings, "discover_interface_list", "static"),
						),
					},
					{
						Config: testAccIpNeighborDiscoverySettingsConfig("none", "disabled", "tx-and-rx", `["cdp", "lldp", "mndp"]`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIpNeighborDiscoverySettings, "discover_interface_list", "none"),
						),
					},
					{
						ResourceName:      testIpNeighborDiscoverySettings,
						ImportState:       true,
						ImportStateId:     ".", // as documented
						ImportStateVerify: true,
					},
				},
			})
		})
	}
}

// Only a router with PoE has lldp_poe_power, and no CHR. A removed line leaves it as it is, and the plan says nothing:
// nobody has measured on every release what a new router has.
func TestAccIpNeighborDiscoverySettingsPoePower(t *testing.T) {
	const path, field = "/ip/neighbor/discovery-settings", "lldp-poe-power"
	config := func(line string) string {
		return fmt.Sprintf("%s\nresource \"routeros_ip_neighbor_discovery_settings\" \"test\" {\n  %s\n}\n", providerConfig, line)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRestoreItem(t, path, nil, field)
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					if item, err := testReadItem(path, nil); err != nil {
						t.Fatal(err)
					} else if _, ok := item[field]; !ok {
						t.Skip("needs a router with PoE: this one has no " + field)
					}
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("lldp_poe_power = true"), Check: testCheckMenuValue(path, field, "true")},
					{Config: config("lldp_poe_power = false"), Check: testCheckMenuValue(path, field, "false")},
					{
						Config: config(""),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(testIpNeighborDiscoverySettings, plancheck.ResourceActionNoop),
						}},
						Check: testCheckMenuValue(path, field, "false"),
					},
				},
			})
		})
	}
}

func testAccIpNeighborDiscoverySettingsConfig(iflist, lldp, mode, proto string) string {
	return fmt.Sprintf(`%v

resource "routeros_ip_neighbor_discovery_settings" "test" {
	discover_interface_list  = "%v"
	lldp_med_net_policy_vlan = "%v"
	mode                     = "%v"
	protocol                 =  %v
}
`, providerConfig, iflist, lldp, mode, proto)
}
