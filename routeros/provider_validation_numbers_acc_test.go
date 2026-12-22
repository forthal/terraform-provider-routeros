package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The number of an autonomous system in each form RouterOS takes: the plan
// after each apply is empty (resource.Test checks it).
func TestAccAsNumbers(t *testing.T) {
	config := func(as, pair string) string {
		return fmt.Sprintf(`%s
resource "routeros_routing_bgp_instance" "t049" {
  name     = "t049as"
  as       = "%[3]s"
  disabled = true
}

resource "routeros_routing_bgp_template" "t049" {
  name     = "t049as"
  as       = "%[2]s"
  disabled = true
}

resource "routeros_routing_bgp_connection" "t049" {
  name     = "t049as"
  as       = "%[2]s"
  instance = routeros_routing_bgp_instance.t049.name
  disabled = true
  local {
    role = "ebgp"
  }
  remote {
    address = "192.0.2.9"
    as      = "%[3]s"
  }
}
`, providerConfig, as, pair)
	}
	check := func(as, pair string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			testCheckRouterItemAttr("routeros_routing_bgp_instance.t049", "/routing/bgp/instance", "as", pair),
			testCheckRouterItemAttr("routeros_routing_bgp_template.t049", "/routing/bgp/template", "as", as),
			testCheckRouterItemAttr("routeros_routing_bgp_connection.t049", "/routing/bgp/connection", "as", as),
			testCheckRouterItemAttr("routeros_routing_bgp_connection.t049", "/routing/bgp/connection", "remote.as", pair),
		)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/routing/bgp/connection", "routeros_routing_bgp_connection"),
				Steps: []resource.TestStep{
					{Config: config("1.10", "43/34"), Check: check("65546", "43/34")},
					{Config: config("65546", "43/34"), PlanOnly: true},
					{Config: config("0x2b", "65000.1/1.10"), Check: check("43", "4259840001/65546")},
					{Config: config("010", "0x2b/010"), Check: check("8", "43/8")},
				},
			})
		})
	}
}
