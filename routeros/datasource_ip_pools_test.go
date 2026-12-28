package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The common test of the resource reads the data source without Terraform; this is the way
// a user does. The counters of a pool are what the resource does not have.
func TestAccDatasourceIpPools(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/pool", "routeros_ip_pool"),
				Steps: []resource.TestStep{{
					Config: providerConfig + `
resource "routeros_ip_pool" "test" {
  count  = 2
  name   = "t062-${count.index}"
  ranges = ["192.0.2.${count.index * 16 + 1}-192.0.2.${count.index * 16 + 10}"]
}

data "routeros_ip_pools" "one" {
  filter     = { name = "t062-1" }
  depends_on = [routeros_ip_pool.test]
}

data "routeros_ip_pools" "both" {
  match {
    property = "id"
    values   = routeros_ip_pool.test[*].id
  }
}
`,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr("data.routeros_ip_pools.one", "pools.#", "1"),
						resource.TestCheckResourceAttrPair("data.routeros_ip_pools.one", "pools.0.id", "routeros_ip_pool.test.1", "id"),
						resource.TestCheckResourceAttr("data.routeros_ip_pools.one", "pools.0.ranges.0", "192.0.2.17-192.0.2.26"),
						resource.TestCheckResourceAttr("data.routeros_ip_pools.one", "pools.0.total", "10"),
						resource.TestCheckResourceAttr("data.routeros_ip_pools.one", "pools.0.used", "0"),
						resource.TestCheckResourceAttr("data.routeros_ip_pools.one", "pools.0.available", "10"),
						resource.TestCheckResourceAttr("data.routeros_ip_pools.both", "pools.#", "2"),
					),
				}},
			})
		})
	}
}
