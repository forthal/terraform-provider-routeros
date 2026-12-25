package routeros

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testBGPTemplateAddress = "routeros_routing_bgp_template.test"

func TestAccBGPTemplateTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/bgp/template", "routeros_routing_bgp_template"),
				Steps: []resource.TestStep{
					{
						Config: testAccBGPTemplateConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testBGPTemplateAddress),
							resource.TestCheckResourceAttr(testBGPTemplateAddress, "name", "test-template"),
							resource.TestCheckResourceAttr(testBGPTemplateAddress, "input.0.accept_communities", "test-communities"),
							resource.TestCheckResourceAttr(testBGPTemplateAddress, "input.0.accept_large_communities", "test-large-communities"),
							resource.TestCheckResourceAttr(testBGPTemplateAddress, "output.0.as_override", "true"),
							resource.TestCheckResourceAttr(testBGPTemplateAddress, "output.0.remove_private_as", "true"),
							testCheckSet(testBGPTemplateAddress, "output.0.add_path", "ip"),
							testCheckSet(testBGPTemplateAddress, "input.0.add_path", "ipv6"),
						),
					},
					{
						// vpnv6 and evpn address families.
						Config: strings.Replace(testAccBGPTemplateConfig(), `as   = 65521`,
							"as   = 65521\n  address_families = [\"ipv6\", \"vpnv6\", \"evpn\"]", 1),
						Check: testCheckSet(testBGPTemplateAddress, "address_families", "ipv6", "vpnv6", "evpn"),
					},
					{
						Config: strings.Replace(strings.Replace(testAccBGPTemplateConfig(),
							"  input {\n", "  input {\n\tattr_error_handling = \"revised\"\n", 1),
							"  output {\n", "  output {\n    network_blackhole = true\n", 1),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testBGPTemplateAddress, "input.0.attr_error_handling", "revised"),
							resource.TestCheckResourceAttr(testBGPTemplateAddress, "output.0.network_blackhole", "true"),
						),
					},
					{
						// add_path_out without an output block: the plan after the refresh is empty.
						Config: testAccBGPTemplateAddPathOutConfig(),
						Check:  resource.TestCheckResourceAttr(testBGPTemplateAddress, "add_path_out", "all"),
					},
				},
			})
		})
	}
}

func testAccBGPTemplateConfig() string {
	return providerConfig + `

resource "routeros_routing_bgp_template" "test" {
  name = "test-template"
  as   = 65521
  input {
	limit_process_routes_ipv4 = 5
	limit_process_routes_ipv6 = 5
	accept_communities        = "test-communities"
	accept_large_communities  = "test-large-communities"
	add_path                  = ["ipv6"]
  }
  output {
    affinity             = "alone"
    keep_sent_attributes = true
    default_originate    = "never"
    as_override          = true
    remove_private_as    = true
    add_path             = ["ip"]
  }
  // save_to = "bgp.dump"
}
`
}

func testAccBGPTemplateAddPathOutConfig() string {
	return providerConfig + `

resource "routeros_routing_bgp_template" "test" {
  name         = "test-template"
  as           = 65521
  add_path_out = "all"
}
`
}

// RouterOS reports inactive of a disabled template, and leaves it out of the
// others.
func TestAccBGPTemplateTest_inactive(t *testing.T) {
	config := func(disabled bool) string {
		return fmt.Sprintf(`%s
resource "routeros_routing_bgp_template" "test" {
  name     = "t049-inactive"
  as       = "65000"
  disabled = %v
}
`, providerConfig, disabled)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			var steps []resource.TestStep
			for _, disabled := range []bool{true, false, true} {
				steps = append(steps, resource.TestStep{Config: config(disabled),
					Check: resource.TestCheckResourceAttr(testBGPTemplateAddress, "inactive", strconv.FormatBool(disabled))})
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/bgp/template", "routeros_routing_bgp_template"),
				Steps:                    steps,
			})
		})
	}
}
