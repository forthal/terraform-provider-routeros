package routeros

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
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

// arp_gratuitous has three states, as fragment of the firewall rules: not set, the rule matches both.
func TestAccBridgeFilterArpGratuitous(t *testing.T) {
	const path, address = "/interface/bridge/filter", testBridgeFilterRule
	config := func(comment, value string) string {
		if value != "" {
			value = "arp_gratuitous = " + value
		}
		return providerConfig + `
resource "routeros_interface_bridge_filter" "rule" {
  chain        = "forward"
  action       = "accept"
  disabled     = true
  mac_protocol = "arp"
  comment      = "` + comment + `"
  ` + value + `
}
`
	}
	onRouter := func(want string) resource.TestCheckFunc {
		return testCheckRouterItemAttr(address, path, "arp-gratuitous", want)
	}
	update := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
	}}
	run := func(name string, steps ...resource.TestStep) {
		for _, transport := range testNames {
			t.Run(name+"/"+transport, func(t *testing.T) {
				// As in testAccStateUpgradeFromRelease.
				t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
				for i := range steps {
					if steps[i].ExternalProviders == nil {
						steps[i].ProviderFactories = testAccProviderFactories
					}
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, transport)
					},
					CheckDestroy: testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
					Steps:        steps,
				})
			})
		}
	}
	run("values",
		resource.TestStep{Config: config("a", "false"), Check: onRouter("false")},
		resource.TestStep{Config: config("a", `"no"`), PlanOnly: true},
		resource.TestStep{Config: config("b", "false"), Check: onRouter("false")},
		resource.TestStep{Config: config("b", ""), ConfigPlanChecks: update, Check: onRouter("")},
		resource.TestStep{Config: config("c", ""), Check: onRouter("")},
		resource.TestStep{Config: config("c", "true"), ConfigPlanChecks: update, Check: onRouter("true")},
		resource.TestStep{Config: config("c", `"yes"`), PlanOnly: true},
		resource.TestStep{Config: config("c", `"no"`), ConfigPlanChecks: update, Check: onRouter("false")},
		resource.TestStep{Config: config("c", ""), ConfigPlanChecks: update, Check: onRouter("")},
	)
	// Up to 2.12.0 false did not reach the router, and the plan shows that it will.
	run("release",
		resource.TestStep{
			ExternalProviders: map[string]resource.ExternalProvider{
				"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
			},
			Config: config("a", "false"),
		},
		resource.TestStep{Config: config("a", "false"), ConfigPlanChecks: update, Check: onRouter("false")},
	)
	// And true was refused.
	run("release true",
		resource.TestStep{
			ExternalProviders: map[string]resource.ExternalProvider{
				"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
			},
			Config:      config("a", "true"),
			ExpectError: regexp.MustCompile("arp-gratuitous|gratuitous"),
		},
		resource.TestStep{Config: config("a", "true"), Check: onRouter("true")},
	)
}

// Up to 2.12.0 the removal of a number wrote 0: the rule matched 0 only, and the plan after it was empty.
func TestAccBridgeFilterRemovedNumbers(t *testing.T) {
	const path = "/interface/bridge/filter"
	const arp, vlan = "routeros_interface_bridge_filter.arp", "routeros_interface_bridge_filter.vlan"
	config := func(arpMatchers, vlanMatchers string) string {
		return providerConfig + `
resource "routeros_interface_bridge_filter" "arp" {
  chain        = "forward"
  action       = "accept"
  disabled     = true
  mac_protocol = "arp"
  ` + arpMatchers + `
}
resource "routeros_interface_bridge_filter" "vlan" {
  chain        = "forward"
  action       = "accept"
  disabled     = true
  mac_protocol = "vlan"
  ` + vlanMatchers + `
}
`
	}
	with := func(hardware, ingress, id, priority string) string {
		return config("arp_hardware_type = "+hardware+"\n  ingress_priority = "+ingress, "vlan_id = "+id+"\n  vlan_priority = "+priority)
	}
	onRouter := func(hardware, ingress, id, priority string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			testCheckRouterItemAttr(arp, path, "arp-hardware-type", hardware),
			testCheckRouterItemAttr(arp, path, "ingress-priority", ingress),
			testCheckRouterItemAttr(vlan, path, "vlan-id", id),
			testCheckRouterItemAttr(vlan, path, "vlan-priority", priority),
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
				CheckDestroy:      testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
				Steps: []resource.TestStep{
					{Config: with("1", "4", "10", "3"), Check: onRouter("1", "4", "10", "3")},
					{Config: config("", ""), Check: onRouter("", "", "", "")},
					{Config: with("1", "4", "10", "3"), Check: onRouter("1", "4", "10", "3")},
					{Config: with("0", "0", "0", "0"), Check: onRouter("0", "0", "0", "0")},
					{Config: with("0", "0", "0", "0"), Taint: []string{arp, vlan}, Check: onRouter("0", "0", "0", "0")},
				},
			})
		})
	}
}
