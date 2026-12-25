package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testRoutingOspfInstance = "routeros_routing_ospf_instance.test_routing_ospf_instance"

func TestAccRoutingOspfInstanceTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/ospf/instance", "routeros_routing_ospf_instance"),
				Steps: []resource.TestStep{
					{
						Config: testAccCheckRoutingOspfInstanceConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testRoutingOspfInstance),
							resource.TestCheckResourceAttr(testRoutingOspfInstance, "name", "test_routing_ospf_instance"),
							testCheckRouterItemAttr(testRoutingOspfInstance, "/routing/ospf/instance", "use-dn", ""),
						),
					},
					{
						// use_dn has three states: unset (above), yes or no, and unset again.
						Config: strings.Replace(testAccCheckRoutingOspfInstanceConfig(), "disabled	= false",
							"disabled	= false\n\tuse_dn		= \"no\"", 1),
						Check: testCheckRouterItemAttr(testRoutingOspfInstance, "/routing/ospf/instance", "use-dn", "false"),
					},
					{
						Config: strings.Replace(testAccCheckRoutingOspfInstanceConfig(), "disabled	= false",
							"disabled	= false\n\tuse_dn		= \"yes\"", 1),
						Check: testCheckRouterItemAttr(testRoutingOspfInstance, "/routing/ospf/instance", "use-dn", "true"),
					},
					{
						// Leaving the attribute out does not change it on the router.
						Config: testAccCheckRoutingOspfInstanceConfig(),
						Check:  testCheckRouterItemAttr(testRoutingOspfInstance, "/routing/ospf/instance", "use-dn", "true"),
					},
					{
						Config: strings.Replace(testAccCheckRoutingOspfInstanceConfig(), "disabled	= false",
							"disabled	= false\n\tuse_dn		= \"\"", 1),
						Check: testCheckRouterItemAttr(testRoutingOspfInstance, "/routing/ospf/instance", "use-dn", ""),
					},
				},
			})

		})
	}
}

func testAccCheckRoutingOspfInstanceConfig() string {
	return providerConfig + `
resource "routeros_routing_ospf_instance" "test_routing_ospf_instance" {
	name   		= "test_routing_ospf_instance"
	disabled	= false
  }
`
}
