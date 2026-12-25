package routeros

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// www-ssl is on in every test router: the tests over REST go through it.
func TestAccDatasourceIpServicesTest_basic(t *testing.T) {
	const all, one = "data.routeros_ip_services.all", "data.routeros_ip_services.one"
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
						Config: providerConfig + `
data "routeros_ip_services" "all" {}
data "routeros_ip_services" "one" {
  filter = {
    name = "www-ssl"
  }
}
data "routeros_ip_services" "id" {
  filter = {
    id = data.routeros_ip_services.one.services[0].id
  }
}
data "routeros_ip_services" "dynamic" {
  filter = {
    dynamic = true
  }
}
data "routeros_ip_services" "static" {
  match {
    property = "dynamic"
    values   = ["false"]
  }
}
`,
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttrWith(all, "services.#", func(v string) error {
								// api, api-ssl, ftp, ssh, telnet, winbox, www, www-ssl
								if n, err := strconv.Atoi(v); err != nil || n < 8 {
									return fmt.Errorf("%s services, want 8 or more", v)
								}
								return nil
							}),
							resource.TestCheckResourceAttr(one, "services.#", "1"),
							resource.TestCheckResourceAttr(one, "services.0.name", "www-ssl"),
							resource.TestCheckResourceAttr(one, "services.0.port", "443"),
							resource.TestCheckResourceAttr(one, "services.0.proto", "tcp"),
							resource.TestCheckResourceAttr(one, "services.0.disabled", "false"),
							resource.TestCheckResourceAttr(one, "services.0.dynamic", "false"),
							resource.TestCheckResourceAttr("data.routeros_ip_services.id", "services.#", "1"),
							resource.TestCheckResourceAttr("data.routeros_ip_services.id", "services.0.name", "www-ssl"),
							// Each list has only services of its kind, and dynamic of the configuration counts, too.
							resource.TestCheckResourceAttr("data.routeros_ip_services.dynamic", "services.#", "0"),
							resource.TestCheckResourceAttr("data.routeros_ip_services.static", "dynamic_services.#", "0"),
							resource.TestCheckResourceAttrPair("data.routeros_ip_services.static", "services.#", all, "services.#"),
						),
					},
				},
			})
		})
	}
}
