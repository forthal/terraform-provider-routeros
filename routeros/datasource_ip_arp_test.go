package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testDatasourceIpArp = "data.routeros_ip_arp.data"

func TestAccDatasourceIpArpTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/arp", "routeros_ip_arp"),
				Steps: []resource.TestStep{
					{
						Config: testAccDatasourceIpArpConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testDatasourceIpArp),
							resource.TestCheckTypeSetElemNestedAttrs(testDatasourceIpArp, "data.*",
								map[string]string{"address": "192.0.2.130", "comment": "t045 a, b"}),
							resource.TestCheckResourceAttr("data.routeros_ip_arp.comment", "data.#", "1"),
							resource.TestCheckResourceAttr("data.routeros_ip_arp.comment", "data.0.address", "192.0.2.130"),
						),
					},
				},
			})

		})
	}
}

func testAccDatasourceIpArpConfig() string {
	return providerConfig + `

resource "routeros_interface_bridge" "test" {
  name = "t045arp"
}

resource "routeros_ip_arp" "test" {
  address     = "192.0.2.130"
  interface   = routeros_interface_bridge.test.name
  mac_address = "02:00:00:00:45:01"
  comment     = "t045 a, b"
}

data "routeros_ip_arp" "data" {
  depends_on = [routeros_ip_arp.test]
}

data "routeros_ip_arp" "comment" {
  match {
    property = "comment"
    values   = ["t045", "t045 a, b"]
  }
  depends_on = [routeros_ip_arp.test]
}
`
}
