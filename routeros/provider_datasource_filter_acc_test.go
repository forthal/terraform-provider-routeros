package routeros

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// testAccMatch runs the steps over both transports.
func testAccMatch(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testCheckResourceDestroy("/ip/firewall/address-list", "routeros_ip_firewall_addr_list"),
					testCheckResourceDestroy("/ip/firewall/filter", "routeros_ip_firewall_filter"),
					testCheckResourceDestroy("/interface/bridge", "routeros_interface_bridge"),
				),
				Steps: steps,
			})
		})
	}
}

// How RouterOS works out a query with several values, and that a value is one
// value whatever characters it has: each has a neighbour that a value cut or
// decoded at that character finds instead.
func TestAccDatasourceMatch_values(t *testing.T) {
	comments := []string{"t045", "t045a", "t045,t045a", "t045 a", "t045=a", "t045?a", "t045#a", "t045&a", "t045|a", "t045%41",
		"#|", "żółć", "none"}
	quoted := make([]string, len(comments))
	for i, comment := range comments {
		quoted[i] = fmt.Sprintf("%q", comment)
	}
	config := providerConfig + fmt.Sprintf(`
locals {
	comments = [%s]
}

resource "routeros_ip_firewall_addr_list" "test" {
	count   = length(local.comments)
	list    = "t045-${count.index %% 2}"
	address = "192.0.2.${count.index + 1}"
	comment = local.comments[count.index]
}

data "routeros_ip_firewall" "one" {
	count = length(local.comments)
	address_list {
		match {
			property = "comment"
			values   = [local.comments[count.index]]
		}
	}
	depends_on = [routeros_ip_firewall_addr_list.test]
}

# Every comment but the last, and many that no entry has.
data "routeros_ip_firewall" "all" {
	address_list {
		match {
			property = "comment"
			values   = concat([for i in range(200) : "t045-none-${i}"], slice(local.comments, 0, length(local.comments) - 1))
		}
	}
	depends_on = [routeros_ip_firewall_addr_list.test]
}

data "routeros_ip_firewall" "joined" {
	address_list {
		filter = { list = "t045-0" }
		match {
			property = "comment"
			values   = ["t045", "t045a", "t045,t045a"]
		}
		match {
			property = "address"
			values   = ["192.0.2.2", "192.0.2.3"]
		}
	}
	address_list {
		match {
			property = "id"
			values   = [routeros_ip_firewall_addr_list.test[1].id, routeros_ip_firewall_addr_list.test[4].id]
		}
	}
	depends_on = [routeros_ip_firewall_addr_list.test]
}
`, strings.Join(quoted, ", "))

	var checks []resource.TestCheckFunc
	for i, comment := range comments {
		one := fmt.Sprintf("data.routeros_ip_firewall.one.%d", i)
		checks = append(checks,
			resource.TestCheckResourceAttr(one, "address_list.#", "1"),
			resource.TestCheckResourceAttr(one, "address_list.0.comment", comment))
	}
	const all, joined = "data.routeros_ip_firewall.all", "data.routeros_ip_firewall.joined"
	checks = append(checks,
		resource.TestCheckResourceAttr(all, "address_list.#", fmt.Sprint(len(comments)-1)),
		resource.TestCheckResourceAttr(joined, "address_list.#", "3"),
		resource.TestCheckResourceAttr(joined, "address_list.0.comment", "t045,t045a"),
		resource.TestCheckTypeSetElemNestedAttrs(joined, "address_list.*", map[string]string{"comment": "t045a"}),
		resource.TestCheckTypeSetElemNestedAttrs(joined, "address_list.*", map[string]string{"comment": "t045=a"}))

	testAccMatch(t, resource.TestStep{Config: config, Check: resource.ComposeAggregateTestCheckFunc(checks...)})
}

// A list of RouterOS is one value, the text RouterOS shows.
func TestAccDatasourceMatch_connectionState(t *testing.T) {
	const both, one = "data.routeros_ip_firewall.both", "data.routeros_ip_firewall.one"
	testAccMatch(t, resource.TestStep{
		Config: providerConfig + `
resource "routeros_ip_firewall_filter" "test" {
	count            = 3
	chain            = "t045"
	action           = "accept"
	comment          = ["a", "b", "c"][count.index]
	connection_state = [["established", "related"], ["established"], ["new"]][count.index]
}

data "routeros_ip_firewall" "both" {
	rules {
		filter = { chain = "t045" }
		match {
			property = "connection_state"
			values   = ["established,related", "new"]
		}
	}
	depends_on = [routeros_ip_firewall_filter.test]
}

data "routeros_ip_firewall" "one" {
	rules {
		filter = { chain = "t045" }
		match {
			property = "connection_state"
			values   = ["established", "related"]
		}
	}
	depends_on = [routeros_ip_firewall_filter.test]
}
`,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(both, "rules.#", "2"),
			resource.TestCheckTypeSetElemNestedAttrs(both, "rules.*", map[string]string{"comment": "a"}),
			resource.TestCheckTypeSetElemNestedAttrs(both, "rules.*", map[string]string{"comment": "c"}),
			resource.TestCheckResourceAttr(one, "rules.#", "1"),
			resource.TestCheckResourceAttr(one, "rules.0.comment", "b"),
		),
	})
}

// The same items with the same fields as filter gives, and what the plan refuses.
func TestAccDatasourceMatch_interfaces(t *testing.T) {
	config := func(property, values string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_interface_bridge" "test" {
	count = 2
	name  = ["t045,a", "t045 b"][count.index]
}

data "routeros_interfaces" "match" {
	match {
		property = %q
		values   = %s
	}
	match {
		property = "type"
		values   = ["bridge", "vlan"]
	}
	depends_on = [routeros_interface_bridge.test]
}

data "routeros_interfaces" "filter" {
	filter     = { name = "t045,a" }
	depends_on = [routeros_interface_bridge.test]
}
`, property, values)
	}
	refused := func(property, values, message string) resource.TestStep {
		return resource.TestStep{Config: config(property, values), PlanOnly: true, ExpectError: regexp.MustCompile(message)}
	}
	const match, filter = "data.routeros_interfaces.match", "data.routeros_interfaces.filter"
	testAccMatch(t,
		refused("nam", `["t045,a"]`, `expected match\.0\.property to be one of`),
		refused("name", `[]`, `(?s)values.*1 item`),
		refused("name", `["t045,a", ""]`, `not be an empty string`),
		resource.TestStep{
			Config: config("name", `["t045,a", "t045 b", "lo", "t045"]`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(match, "interfaces.#", "2"),
				resource.TestCheckTypeSetElemNestedAttrs(match, "interfaces.*", map[string]string{"name": "t045,a"}),
				resource.TestCheckTypeSetElemNestedAttrs(match, "interfaces.*", map[string]string{"name": "t045 b"}),
			),
		},
		resource.TestStep{
			Config: config("name", `["t045,a", "t045"]`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(match, "interfaces.#", "1"),
				resource.TestCheckResourceAttrPair(match, "interfaces.0.id", filter, "interfaces.0.id"),
				resource.TestCheckResourceAttrPair(match, "interfaces.0.mac_address", filter, "interfaces.0.mac_address"),
				resource.TestCheckResourceAttrPair(match, "interfaces.0.mtu", filter, "interfaces.0.mtu"),
				resource.TestCheckResourceAttrPair(match, "interfaces.0.l2mtu", filter, "interfaces.0.l2mtu"),
				resource.TestCheckResourceAttrPair(match, "interfaces.0.dynamic", filter, "interfaces.0.dynamic"),
			),
		},
	)
}
