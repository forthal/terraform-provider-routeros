package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testBGPConnectionAddress = "routeros_routing_bgp_connection.test"

func TestAccBGPConnectionTest_basic(t *testing.T) {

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
					{
						Config: testAccBGPConnectionConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testBGPConnectionAddress),
							resource.TestCheckResourceAttr(testBGPConnectionAddress, "name", "neighbor-test"),
						),
					},
					{
						// vpnv6 and evpn address families.
						Config: strings.Replace(testAccBGPConnectionConfig(), `address_families        = ["ip"]`,
							`address_families        = ["ip", "vpnv6", "evpn"]`, 1),
						Check: testCheckSet(testBGPConnectionAddress, "address_families", "ip", "vpnv6", "evpn"),
					},
					{
						Config: strings.Replace(strings.Replace(testAccBGPConnectionConfig(),
							"\tinput {\n", "\tinput {\n\t\tattr_error_handling = \"revised\"\n", 1),
							"\toutput {\n", "\toutput {\n\t\tnetwork_blackhole = true\n", 1),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testBGPConnectionAddress, "input.0.attr_error_handling", "revised"),
							resource.TestCheckResourceAttr(testBGPConnectionAddress, "output.0.network_blackhole", "true"),
						),
					},
					{
						// add_path_out maps to output.add-path, also on refresh.
						Config: strings.Replace(testAccBGPConnectionConfig(), `add_path_out            = "none"`,
							`add_path_out            = "all"`, 1),
						Check: resource.TestCheckResourceAttr(testBGPConnectionAddress, "add_path_out", "all"),
					},
					{
						// A change on the router shows up in the plan.
						PreConfig: func() { testBGPConnectionSet(t, "neighbor-test", "output.add-path", "") },
						Config: strings.Replace(testAccBGPConnectionConfig(), `add_path_out            = "none"`,
							`add_path_out            = "all"`, 1),
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					},
					{
						// output.add_path and input.add_path, without add_path_out.
						Config: testAccBGPConnectionAddPathConfig(),
						Check: resource.ComposeTestCheckFunc(
							testCheckSet(testBGPConnectionAddress, "output.0.add_path", "ipv6"),
							testCheckSet(testBGPConnectionAddress, "input.0.add_path", "ip", "ipv6"),
						),
					},
					{
						// add_path_out follows output.add_path on refresh (the API's set
						// returns nothing, so only a read updates it).
						Config: testAccBGPConnectionAddPathConfig(),
						Check:  resource.TestCheckResourceAttr(testBGPConnectionAddress, "add_path_out", "all"),
					},
					{
						// Removing add_path from the output block turns it off.
						Config: strings.Replace(testAccBGPConnectionAddPathConfig(), "\t\tadd_path = [\"ipv6\"]\n", "", 1),
						Check:  testCheckSet(testBGPConnectionAddress, "output.0.add_path"),
					},
					{
						Config: strings.Replace(testAccBGPConnectionAddPathConfig(), "\t\tadd_path = [\"ipv6\"]\n", "", 1),
						Check:  resource.TestCheckResourceAttr(testBGPConnectionAddress, "add_path_out", "none"),
					},
					{
						// Removing the output block unsets its fields on the router (upstream issue #1010: the
						// provider panicked).
						Config: testAccBGPConnectionWithoutOutput(
							strings.Replace(testAccBGPConnectionAddPathConfig(), "\t\tadd_path = [\"ipv6\"]\n", "", 1), ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testBGPConnectionAddress, "output.#", "0"),
							testBGPConnectionHasNo("neighbor-test", "output."),
						),
					},
					{
						// add_path_out without an output block: the plan after the refresh does not remove the block
						// the read builds from output.add-path.
						Config: testAccBGPConnectionWithoutOutput(strings.Replace(testAccBGPConnectionConfig(),
							`add_path_out            = "none"`, `add_path_out            = "all"`, 1), ""),
						Check: resource.TestCheckResourceAttr(testBGPConnectionAddress, "add_path_out", "all"),
					},
					{
						// Leaving out add_path_out too removes the block.
						Config: testAccBGPConnectionWithoutOutput(testAccBGPConnectionAddPathConfig(), ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testBGPConnectionAddress, "output.#", "0"),
							testBGPConnectionHasNo("neighbor-test", "output."),
						),
					},
					{
						// add_path_out follows the removed output.add-path on refresh instead of keeping "all".
						Config: testAccBGPConnectionWithoutOutput(testAccBGPConnectionAddPathConfig(), ""),
						Check:  resource.TestCheckResourceAttr(testBGPConnectionAddress, "add_path_out", "none"),
					},
					{
						Config: testAccBGPConnectionConfig(),
						Check:  testCheckSet(testBGPConnectionAddress, "output.0.redistribute", "rip", "bgp"),
					},
					{
						// With ignore_changes, a block left out of the configuration stays on the router while
						// another attribute changes.
						Config: testAccBGPConnectionWithoutOutput(testAccBGPConnectionConfig(),
							"\tcomment = \"t021\"\n\tlifecycle {\n\t\tignore_changes = [output]\n\t}\n"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testBGPConnectionAddress, "comment", "t021"),
							testCheckSet(testBGPConnectionAddress, "output.0.redistribute", "rip", "bgp"),
						),
					},
				},
			})
		})
	}
}

func testAccBGPConnectionConfig() string {
	return providerConfig + `
resource "routeros_routing_bgp_instance" "test" {
	as        = "65550"
	name      = "bgp-instance-test"
	router_id = "0.0.0.1"
}

resource "routeros_routing_bgp_connection" "test" {
	add_path_out            = "none"
	address_families        = ["ip"]
	as                      = "65550"
	cisco_vpls_nlri_len_fmt = "auto-bits"
	instance                = routeros_routing_bgp_instance.test.name
	connect                 = true
	hold_time               = "infinity"
	input {
		accept_communities        = "111"
		accept_ext_communities    = "222"
		accept_large_communities  = "444"
		accept_nlri               = ""
		affinity                  = "alone"
		allow_as                  = "0"
		filter                    = ""
		limit_process_routes_ipv4 = 5
		limit_process_routes_ipv6 = 2
	}
	keepalive_time = "4m"
	listen         = true
	local {
		address = "127.0.0.1"
		port    = 22334
		role    = "ebgp"
		ttl     = "5"
	}
	multihop       = true
	name           = "neighbor-test"
	nexthop_choice = "default"
	output {
		affinity                       = "alone"
		as_override                    = true
		default_originate              = "never"
		default_prepend                = "1"
		filter_chain                   = ""
		filter_select                  = ""
		keep_sent_attributes           = true
		network                        = ""
		no_client_to_client_reflection = true
		no_early_cut                   = true
		redistribute                   = ["rip", "bgp"]
		remove_private_as              = true
	}
	remote {
		address    = "172.17.0.1"
		allowed_as = "1111"
		as         = "12345"
		port       = "11223"
		ttl        = "5"
	}
	routing_table = "main"
	save_to       = "bgp.dump"
	tcp_md5_key   = "poipoipoipoipoi"
	templates     = []
	use_bfd       = "true"
	vrf           = "main"
}	  
`
}

func testAccBGPConnectionAddPathConfig() string {
	c := strings.Replace(testAccBGPConnectionConfig(), "\tadd_path_out            = \"none\"\n", "", 1)
	c = strings.Replace(c, "\tinput {\n", "\tinput {\n\t\tadd_path = [\"ip\", \"ipv6\"]\n", 1)
	return strings.Replace(c, "\toutput {\n", "\toutput {\n\t\tadd_path = [\"ipv6\"]\n", 1)
}

// A connection without address_families follows its template, also after an
// update of another attribute.
func TestAccBGPConnectionTemplateFamilies(t *testing.T) {
	config := func(families, comment string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_routing_bgp_instance" "test" {
	as        = "65550"
	name      = "t046-families"
	router_id = "0.0.0.1"
}
resource "routeros_routing_bgp_template" "test" {
	as               = "65550"
	name             = "t046-families"
	address_families = %s
}
resource "routeros_routing_bgp_connection" "test" {
	as        = "65550"
	name      = "t046-families"
	comment   = %q
	instance  = routeros_routing_bgp_instance.test.name
	templates = [routeros_routing_bgp_template.test.name]
	disabled  = true
	local {
		role = "ebgp"
	}
	remote {
		address = "192.0.2.10"
	}
}
`, families, comment)
	}
	inherits := func(want ...string) resource.TestCheckFunc {
		return testCheckRouterItemValues(testBGPConnectionAddress, "/routing/bgp/connection", "afi", want...)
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
					{Config: config(`["ip", "ipv6"]`, "one"), Check: inherits("ip", "ipv6")},
					{Config: config(`["ip", "ipv6"]`, "two"), Check: inherits("ip", "ipv6")},
					// Families written by the step before would stay.
					{Config: config(`["ip"]`, "two"), Check: inherits("ip")},
				},
			})
		})
	}
}

// A connection takes the hold time of its template, also after an update of
// another attribute.
func TestAccBGPConnectionTemplateHoldTime(t *testing.T) {
	config := func(hold, comment string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_routing_bgp_instance" "test" {
	as        = "65551"
	name      = "t035-hold"
	router_id = "0.0.0.1"
}
resource "routeros_routing_bgp_template" "test" {
	as        = "65551"
	name      = "t035-hold"
	hold_time = %q
}
resource "routeros_routing_bgp_connection" "test" {
	as        = "65551"
	name      = "t035-hold"
	comment   = %q
	instance  = routeros_routing_bgp_instance.test.name
	templates = [routeros_routing_bgp_template.test.name]
	disabled  = true
	local {
		role = "ebgp"
	}
	remote {
		address = "192.0.2.11"
	}
}
`, hold, comment)
	}
	holds := func(want string) resource.TestCheckFunc {
		return testCheckRouterItemValues(testBGPConnectionAddress, "/routing/bgp/connection", "hold-time", want)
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
					{Config: config("5m", "one"), Check: holds("5m")},
					{Config: config("5m", "two"), Check: holds("5m")},
					// A hold time written by the step before would stay.
					{Config: config("4m", "two"), Check: holds("4m")},
				},
			})
		})
	}
}

// testBGPConnectionSet changes a parameter of a BGP connection on the router,
// outside Terraform.
func testBGPConnectionSet(t *testing.T, name, param, value string) {
	t.Helper()
	const path = "/routing/bgp/connection"
	c := testAccProvider.Meta().(Client)
	items, err := ReadItemsFiltered([]string{"name=" + name}, path, c)
	if err != nil || len(*items) != 1 {
		t.Fatalf("BGP connection %s: %v %v", name, items, err)
	}
	id := (*items)[0].GetID(Id)
	if _, err := UpdateItem(&ItemId{Id, id}, path, MikrotikItem{param: value}, c); err != nil {
		t.Fatal(err)
	}
}

// testAccBGPConnectionWithoutOutput removes the output block from the configuration c and adds extra to the
// connection.
func testAccBGPConnectionWithoutOutput(c, extra string) string {
	start := strings.Index(c, "\toutput {\n")
	end := start + strings.Index(c[start:], "\t}\n") + len("\t}\n")
	return c[:start] + extra + c[end:]
}

// testBGPConnectionHasNo checks that the router reports no parameter starting with prefix for the BGP
// connection.
func testBGPConnectionHasNo(name, prefix string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		items, err := ReadItemsFiltered([]string{"name=" + name}, "/routing/bgp/connection", testAccProvider.Meta().(Client))
		if err != nil {
			return err
		}
		if len(*items) != 1 {
			return fmt.Errorf("BGP connection %s: %d items", name, len(*items))
		}
		for k, v := range (*items)[0] {
			if strings.HasPrefix(k, prefix) {
				return fmt.Errorf("BGP connection %s still has %s=%q", name, k, v)
			}
		}
		return nil
	}
}
