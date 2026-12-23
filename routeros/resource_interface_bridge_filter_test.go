package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testBridgeFilterRule = "routeros_interface_bridge_filter.rule"

func TestAccBridgeFilterTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/interface/bridge/filter", "routeros_interface_bridge_filter"),

				Steps: []resource.TestStep{
					{
						Config: testAccBridgeFilterConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testBridgeFilterRule),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "chain", "forward"),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "action", "drop"),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "log_prefix", "Blocking MS broadcast"),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "comment", "HSIA - Block MS broadcast"),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "ip_protocol", "udp"),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "dst_port", "135-137"),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "mac_protocol", "ip"),
							resource.TestCheckResourceAttr(testBridgeFilterRule, "disabled", "true"),
						),
					},
				},
			})

		})
	}
}

func testAccBridgeFilterConfig() string {
	return providerConfig + `
resource "routeros_interface_bridge_filter" "rule" {
  chain        = "forward"
  action       = "drop"
  log_prefix   = "Blocking MS broadcast"
  comment      = "HSIA - Block MS broadcast"
  ip_protocol  = "udp"
  dst_port     = "135-137"
  mac_protocol = "ip"
  disabled     = true
}
`
}

// The MAC addresses, each in a form that RouterOS writes in another way. Removed, they are cleared.
func TestAccBridgeFilterMacAddresses(t *testing.T) {
	config := func(arp, stp string) string {
		return providerConfig + `
resource "routeros_interface_bridge_filter" "arp" {
  chain        = "forward"
  action       = "accept"
  disabled     = true
  mac_protocol = "arp"
  ` + arp + `
}
resource "routeros_interface_bridge_filter" "stp" {
  chain           = "input"
  action          = "accept"
  disabled        = true
  dst_mac_address = "01-80-c2-00-00-00/ff-ff-ff-ff-ff-ff"
  ` + stp + `
}
`
	}
	const (
		path = "/interface/bridge/filter"
		arp  = `
  arp_dst_mac_address = "02-00-00-00-35-ab/ff-ff-ff-ff-ff-ff"
  arp_src_mac_address = "!02:00:00:00:35:ab/ff:ff:ff:00:00:00"
  src_mac_address     = "0200.0000.35ab/ffff.ffff.ffff"
`
		stp = `
  stp_root_address   = "02-00-00-00-35-ab/ff-ff-ff-ff-ff-ff"
  stp_sender_address = "!02:00:00:00:35:ab/ff:ff:ff:00:00:00"
`
		one  = "02:00:00:00:35:AB/FF:FF:FF:FF:FF:FF"
		many = "!02:00:00:00:35:AB/FF:FF:FF:00:00:00"
	)
	check := func(name string, want map[string]string) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for attr, v := range want {
			checks = append(checks, testCheckRouterItemAttr("routeros_interface_bridge_filter."+name, path, attr, v))
		}
		return resource.ComposeTestCheckFunc(checks...)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
				Steps: []resource.TestStep{
					{
						Config: config(arp, stp),
						Check: resource.ComposeTestCheckFunc(
							check("arp", map[string]string{"arp-dst-mac-address": one, "arp-src-mac-address": many, "src-mac-address": one}),
							check("stp", map[string]string{"dst-mac-address": "01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF",
								"stp-root-address": one, "stp-sender-address": many}),
						),
					},
					{
						Config: config("", ""),
						Check: resource.ComposeTestCheckFunc(
							check("arp", map[string]string{"arp-dst-mac-address": "", "arp-src-mac-address": "", "src-mac-address": ""}),
							check("stp", map[string]string{"stp-root-address": "", "stp-sender-address": ""}),
						),
					},
				},
			})
		})
	}
}
