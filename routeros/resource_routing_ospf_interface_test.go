package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testRoutingOspfInterface = "routeros_routing_ospf_interface.test"

func TestAccRoutingOspfInterfaceTest_basic(t *testing.T) {
	const path = "/routing/ospf/interface"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/ospf/interface", "routeros_routing_ospf_interface"),
				Steps: []resource.TestStep{
					{
						Config: testAccRoutingOspfInterfaceConfig(`interface = "ether3"
type = "ptp"
auth = "sha256"
auth_id = 7
auth_key = "t028-secret"
cost = 20
priority = 5
hello_interval = "15s"
dead_interval = "1m"
retransmit_interval = "6s"
transmit_delay = "2s"
use_bfd = true
passive = true
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testRoutingOspfInterface),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "area", "t028-backbone"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "interface", "ether3"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "type", "ptp"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "auth", "sha256"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "auth-id", "7"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "cost", "20"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "dead-interval", "1m"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "use-bfd", "true"),
							resource.TestCheckResourceAttr(testRoutingOspfInterface, "passive", "true"),
						),
					},
					{
						ResourceName:      testRoutingOspfInterface,
						ImportState:       true,
						ImportStateId:     "comment=t028",
						ImportStateVerify: true,
					},
					{
						// Another way to write the time is no change, nor is what is left out.
						Config: testAccRoutingOspfInterfaceConfig(`dead_interval = "60s"
comment = "t028"`),
						PlanOnly: true,
					},
					{
						// The authentication removed on the router shows up in the plan.
						PreConfig: func() { testRoutingOspfInterfaceUnset(t, "auth") },
						Config: testAccRoutingOspfInterfaceConfig(`auth = "sha256"
comment = "t028"`),
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					},
					{
						Config: testAccRoutingOspfInterfaceConfig(`type = "ptmp-broadcast"
auth = ""
auth_key = ""
cost = 30
use_bfd = false
passive = false`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "type", "ptmp-broadcast"),
							testCheckRouterItemNoValue(testRoutingOspfInterface, path, "auth", false),
							testCheckRouterItemNoValue(testRoutingOspfInterface, path, "auth-key", false),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "cost", "30"),
							resource.TestCheckResourceAttr(testRoutingOspfInterface, "use_bfd", "false"),
							testRoutingOspfInterfaceNotPassive,
						),
					},
				},
			})
		})
	}
}

// testRoutingOspfInterfaceUnset unsets a value of the interface outside Terraform.
func testRoutingOspfInterfaceUnset(t *testing.T, name string) {
	t.Helper()
	const path = "/routing/ospf/interface"
	c := testAccProvider.Meta().(Client)
	items, err := ReadItemsFiltered([]string{"comment=t028"}, path, c)
	if err != nil || len(*items) != 1 {
		t.Fatalf("OSPF interface: %v %v", items, err)
	}
	if _, err := UpdateItem(&ItemId{Id, (*items)[0].GetID(Id)}, path, MikrotikItem{"!" + name: ""}, c); err != nil {
		t.Fatal(err)
	}
}

// RouterOS reports the flag "passive" with an empty value while it is set and
// not at all while it is not, which testCheckRouterItemAttr cannot tell apart.
func testRoutingOspfInterfaceNotPassive(s *terraform.State) error {
	var item MikrotikItem
	if err := testCheckResourceExists(testRoutingOspfInterface, "/routing/ospf/interface", &item)(s); err != nil {
		return err
	}
	if v, ok := item["passive"]; ok {
		return fmt.Errorf("RouterOS reports passive = %q, want it unset", v)
	}
	return nil
}

func TestAccRoutingOspfInterfaceTest_virtualLink(t *testing.T) {
	const path = "/routing/ospf/interface"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/ospf/interface", "routeros_routing_ospf_interface"),
				Steps: []resource.TestStep{
					{
						Config: testAccRoutingOspfInterfaceConfig(`type = "virtual-link"
vlink_neighbor_id = "192.0.2.2"
vlink_transit_area = routeros_routing_ospf_area.transit.name`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "type", "virtual-link"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "vlink-neighbor-id", "192.0.2.2"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "vlink-transit-area", "t028-transit"),
						),
					},
					{
						ResourceName:      testRoutingOspfInterface,
						ImportState:       true,
						ImportStateId:     "vlink-neighbor-id=192.0.2.2",
						ImportStateVerify: true,
					},
					{
						Config: testAccRoutingOspfInterfaceConfig(`vlink_neighbor_id = "192.0.2.3"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "vlink-neighbor-id", "192.0.2.3"),
							testCheckRouterItemAttr(testRoutingOspfInterface, path, "vlink-transit-area", "t028-transit"),
						),
					},
				},
			})
		})
	}
}

func testAccRoutingOspfInterfaceConfig(attributes string) string {
	return providerConfig + `
resource "routeros_routing_ospf_instance" "test" {
  name      = "t028"
  router_id = "192.0.2.1"
}

resource "routeros_routing_ospf_area" "backbone" {
  name     = "t028-backbone"
  area_id  = "0.0.0.0"
  instance = routeros_routing_ospf_instance.test.name
}

resource "routeros_routing_ospf_area" "transit" {
  name     = "t028-transit"
  area_id  = "0.0.0.1"
  instance = routeros_routing_ospf_instance.test.name
}

resource "routeros_routing_ospf_interface" "test" {
area = routeros_routing_ospf_area.backbone.name
` + attributes + `
}
`
}
