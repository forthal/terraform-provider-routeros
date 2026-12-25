package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testDatasourceIpRoutes = "data.routeros_ip_routes.routes"

func TestAccDatasourceIpRoutesTest_basic(t *testing.T) {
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
						Config: testAccDatasourceIpRoutesConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testDatasourceIpRoutes),
						),
					},
				},
			})

		})
	}
}

// The flag without a value, as RouterOS reports it.
func TestDatasourceIpRoutesBlackhole(t *testing.T) {
	for want, item := range map[bool]MikrotikItem{
		true:  {".id": "*1", "dst-address": "192.0.2.128/26", "blackhole": ""},
		false: {".id": "*1", "dst-address": "192.0.2.128/26"},
	} {
		r := DatasourceIPRoutes()
		d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{})
		if diags := r.ReadContext(t.Context(), d, &widenedRouter{item: item}); diags.HasError() {
			t.Fatal(diags)
		}
		if got := d.Get("routes.0.blackhole"); got != want {
			t.Errorf("%v: blackhole = %v", item, got)
		}
	}
}

// RouterOS reports the blackhole flag without a value, and not at all for the
// other routes.
func TestAccDatasourceIpRoutes_blackhole(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/route", "routeros_ip_route"),
				Steps: []resource.TestStep{
					{
						Config: providerConfig + `
resource "routeros_ip_route" "blackhole" {
  dst_address = "192.0.2.128/26"
  gateway     = "192.0.2.1"
  blackhole   = true
}

resource "routeros_ip_route" "gateway" {
  dst_address = "192.0.2.192/26"
  gateway     = "192.0.2.1"
}

data "routeros_ip_routes" "blackhole" {
  filter     = { dst_address = routeros_ip_route.blackhole.dst_address }
  depends_on = [routeros_ip_route.blackhole]
}

data "routeros_ip_routes" "gateway" {
  filter     = { dst_address = routeros_ip_route.gateway.dst_address }
  depends_on = [routeros_ip_route.gateway]
}
`,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("data.routeros_ip_routes.blackhole", "routes.#", "1"),
							resource.TestCheckResourceAttr("data.routeros_ip_routes.blackhole", "routes.0.blackhole", "true"),
							resource.TestCheckResourceAttr("data.routeros_ip_routes.gateway", "routes.#", "1"),
							resource.TestCheckResourceAttr("data.routeros_ip_routes.gateway", "routes.0.blackhole", "false"),
						),
					},
				},
			})
		})
	}
}

func testAccDatasourceIpRoutesConfig() string {
	return providerConfig + `

data "routeros_ip_routes" "routes" {}
`
}
