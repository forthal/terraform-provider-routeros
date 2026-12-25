package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const testRoutingTableAddress = "routeros_routing_table.test_table"

func TestAccRoutingTableTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/table", "routeros_routing_table"),
				Steps: []resource.TestStep{
					{
						Config: testAccRoutingTableConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testRoutingTableAddress),
							resource.TestCheckResourceAttr(testRoutingTableAddress, "name", "to_ISP1"),
						),
					},
				},
			})

		})
	}
}

func testAccRoutingTableConfig() string {
	return providerConfig + `

resource "routeros_routing_table" "test_table" {
	name        = "to_ISP1"
	fib			= false
}
`
}

// Up to 2.12.0 the state had fib = false after a create over REST and after a change, until the next read.
func TestAccRoutingTableFib(t *testing.T) {
	config := func(comment, fib string) string {
		return fmt.Sprintf("%s\nresource \"routeros_routing_table\" \"test_table\" {\n  name = \"t035\"\n  comment = %q\n  %s\n}\n",
			providerConfig, comment, fib)
	}
	state := func(want string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttr(testRoutingTableAddress, "fib", want)
	}
	action := func(a plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testRoutingTableAddress, a)}}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/table", "routeros_routing_table"),
				Steps: []resource.TestStep{
					{Config: config("a", ""), Check: state("true")},
					{Config: config("b", ""), ConfigPlanChecks: action(plancheck.ResourceActionUpdate), Check: state("true")},
					{ResourceName: testRoutingTableAddress, ImportState: true, ImportStateVerify: true},
					{Config: config("b", "fib = false"), ConfigPlanChecks: action(plancheck.ResourceActionReplace), Check: state("false")},
					{Config: config("c", "fib = false"), ConfigPlanChecks: action(plancheck.ResourceActionUpdate), Check: state("false")},
				},
			})
		})
	}
}
