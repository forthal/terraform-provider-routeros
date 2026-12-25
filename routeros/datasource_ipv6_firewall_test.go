package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testDatasourceIPv6Firewall = "data.routeros_ipv6_firewall.fw"

func TestAccDatasourceIPv6FirewallTest_basic(t *testing.T) {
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
						Config: testAccDatasourceIPv6FirewallConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testDatasourceIPv6Firewall),
						),
					},
				},
			})

		})
	}
}

func testAccDatasourceIPv6FirewallConfig() string {
	return providerConfig + `
data "routeros_ipv6_firewall" "fw" {
  mangle {}
  nat {}
  rules {}
}
`
}

// mangle and nat once were in the schema, and not read.
func TestAccDatasourceIPv6Firewall_sections(t *testing.T) {
	const all, some = "data.routeros_ipv6_firewall.all", "data.routeros_ipv6_firewall.some"
	config := providerConfig + `
resource "routeros_ipv6_firewall_mangle" "test" {
  count    = 3
  chain    = "t074"
  action   = "accept"
  disabled = true
  comment  = ["a", "b", "c"][count.index]
}

resource "routeros_ipv6_firewall_nat" "test" {
  count    = 3
  chain    = "t074"
  action   = "accept"
  disabled = true
  comment  = ["d", "e", "f"][count.index]
}

data "routeros_ipv6_firewall" "all" {
  mangle {
    filter = { chain = "t074" }
  }
  nat {
    filter = { chain = "t074" }
  }
  rules {
    filter = { chain = "t074" }
  }
  depends_on = [routeros_ipv6_firewall_mangle.test, routeros_ipv6_firewall_nat.test]
}

data "routeros_ipv6_firewall" "some" {
  mangle {
    filter = { chain = "t074", comment = "b" }
  }
  nat {
    filter = { chain = "t074" }
    match {
      property = "comment"
      values   = ["d", "f"]
    }
  }
  depends_on = [routeros_ipv6_firewall_mangle.test, routeros_ipv6_firewall_nat.test]
}
`
	var checks []resource.TestCheckFunc
	for _, want := range []struct {
		name, list string
		comments   []string
	}{
		{all, "mangle", []string{"a", "b", "c"}}, {all, "nat", []string{"d", "e", "f"}}, {all, "rules", nil},
		{some, "mangle", []string{"b"}}, {some, "nat", []string{"d", "f"}},
	} {
		checks = append(checks, resource.TestCheckResourceAttr(want.name, want.list+".#", fmt.Sprint(len(want.comments))))
		for _, comment := range want.comments {
			checks = append(checks, resource.TestCheckTypeSetElemNestedAttrs(want.name, want.list+".*",
				map[string]string{"comment": comment, "chain": "t074"}))
		}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testCheckResourceDestroy("/ipv6/firewall/mangle", "routeros_ipv6_firewall_mangle"),
					testCheckResourceDestroy("/ipv6/firewall/nat", "routeros_ipv6_firewall_nat"),
				),
				Steps: []resource.TestStep{{Config: config, Check: resource.ComposeAggregateTestCheckFunc(checks...)}},
			})
		})
	}
}
