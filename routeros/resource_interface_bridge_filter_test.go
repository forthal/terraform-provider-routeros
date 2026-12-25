package routeros

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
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
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bridge/filter", "routeros_interface_bridge_filter"),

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
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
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
						steps[i].ProtoV5ProviderFactories = testAccProviderFactories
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
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
				Steps: []resource.TestStep{
					{Config: with("1", "4", "10", "3"), Check: onRouter("1", "4", "10", "3")},
					{Config: config("", ""), Check: onRouter("", "", "", "")},
					{Config: with("1", "4", "10", "3"), Check: onRouter("1", "4", "10", "3")},
					{Config: with("0", "0", "0", "0"), Check: onRouter("0", "0", "0", "0")},
					{Config: with("0", "0", "0", "0"), Taint: []string{arp, vlan}, Check: onRouter("0", "0", "0", "0")},
					// As numbers, neither the removal of 0 nor 0 alone was a change.
					{Config: config("", ""), Check: onRouter("", "", "", "")},
					{Config: config("ingress_priority = 0", "vlan_priority = 0"), Check: onRouter("", "0", "", "0")},
					{Config: config(`ingress_priority = "!0"`, `vlan_id = "!0"`), Check: onRouter("", "!0", "!0", "")},
				},
			})
		})
	}
}

// A 0 that was added to a rule never reached the router up to 2.13.0, and its
// state has it: the plan adds the matcher now.
func TestBridgeFilterZeroOfReleaseState(t *testing.T) {
	const name = "routeros_interface_bridge_filter"
	for _, attr := range []string{"arp_hardware_type", "ingress_priority", "vlan_id", "vlan_priority"} {
		router := &widenedRouter{item: MikrotikItem{"chain": "forward", "action": "accept"}}
		r := newWidenedRun(t, name, router)
		res, err := r.server.UpgradeResourceState(t.Context(), &tfprotov5.UpgradeResourceStateRequest{TypeName: name,
			Version:  int64(Provider().ResourcesMap[name].SchemaVersion - 1),
			RawState: &tfprotov5.RawState{JSON: []byte(`{"id":"*1","chain":"forward","action":"accept","` + attr + `":0}`)}})
		if err != nil || len(res.Diagnostics) > 0 {
			t.Fatal(err, res.Diagnostics)
		}
		r.state = res.UpgradedState
		if got := r.get(attr); got != "0" {
			t.Errorf("%s: %q in the state", attr, got)
		}
		r.read()
		config := map[string]string{"chain": "forward", "action": "accept", attr: "0"}
		planned, apply := r.plan(attr, config)
		if before := r.get(attr); before != "" || planned != "0" {
			t.Errorf("%s: the plan shows %q -> %q", attr, before, planned)
		}
		apply()
		if got := router.item[SnakeToKebab(attr)]; got != "0" {
			t.Errorf("%s: %q on the router", attr, got)
		}
	}
}

// Up to 2.12.0 the removal of a number left a 0 on the router, and up to 2.13.0
// a 0 added to a rule never got there. Both show now, and the apply does what
// the configuration says.
func TestAccBridgeFilterZeroOfRelease(t *testing.T) {
	const path, address = "/interface/bridge/filter", testBridgeFilterRule
	// As in testAccStateUpgradeFromRelease.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	config := func(matcher string) string {
		return providerConfig + `
resource "routeros_interface_bridge_filter" "rule" {
  chain    = "forward"
  action   = "accept"
  disabled = true
  ` + matcher + `
}
`
	}
	release := map[string]resource.ExternalProvider{
		"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				CheckDestroy: testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
				Steps: []resource.TestStep{
					{ExternalProviders: release, Config: config("ingress_priority = 4")},
					{ExternalProviders: release, Config: config(""), Check: testCheckRouterItemAttr(address, path, "ingress-priority", "0")},
					{
						ProtoV5ProviderFactories: testAccProviderFactories,
						Config:                   config(""),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
						}},
						Check: testCheckRouterItemAttr(address, path, "ingress-priority", ""),
					},
				},
			})
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				CheckDestroy: testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
				Steps: []resource.TestStep{
					{ExternalProviders: release, Config: config("")},
					{ExternalProviders: release, Config: config("ingress_priority = 0"),
						Check: testCheckRouterItemAttr(address, path, "ingress-priority", "")},
					{
						ProtoV5ProviderFactories: testAccProviderFactories,
						Config:                   config("ingress_priority = 0"),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
						}},
						Check: testCheckRouterItemAttr(address, path, "ingress-priority", "0"),
					},
				},
			})
		})
	}
}

// passthrough of a rule reaches the router with every change of the configuration. RouterOS never reports it for
// mark-packet, so the test looks at what the rule does: it sends packets out of a bridge, and a second rule counts those
// that the first one lets pass. A rule from which it was removed does the same as one that never had it.
func TestAccBridgeFilterPassthrough(t *testing.T) {
	const path, address, counter = "/interface/bridge/filter", testBridgeFilterRule, "routeros_interface_bridge_filter.count"
	// packets sends some out of the bridge, and returns how many each of the two rules saw.
	packets := func(s *terraform.State) (rule, count int, err error) {
		c, done, err := testRouterClient()
		if err != nil {
			return 0, 0, err
		}
		defer done()
		read := func(name string) int {
			items, e := ReadItems(&ItemId{Id, s.RootModule().Resources[name].Primary.ID}, path, c)
			if e != nil || len(*items) != 1 {
				err = fmt.Errorf("reading %s: %v, %v", name, items, e)
				return 0
			}
			n, e := strconv.Atoi((*items)[0]["packets"])
			if e != nil {
				err = fmt.Errorf("packets of %s: %w", name, e)
			}
			return n
		}
		countBefore, ruleBefore := read(counter), read(address)
		method := crudUnknown // The API has the command in the path.
		if c.GetTransport() == TransportREST {
			method = crudPost
		}
		// Nobody has the address: the router asks for it with ARP, which goes out of the port.
		if e := c.SendRequest(method, &URL{Path: "/ping"}, MikrotikItem{"address": "192.0.2.73", "count": "3"}, nil); e != nil {
			return 0, 0, e
		}
		rule = read(address) - ruleBefore
		return rule, read(counter) - countBefore, err
	}
	passes := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			rule, count, err := packets(s)
			if err != nil {
				return err
			}
			if rule == 0 {
				return errors.New("the rule saw no packets, so the test shows nothing")
			}
			if (count > 0) != want {
				return fmt.Errorf("the rule saw %d packets, and the next one %d: it passes them on: %v, want %v", rule, count, count > 0, want)
			}
			return nil
		}
	}
	for name, action := range map[string]string{
		"mark-packet":  "action = \"mark-packet\"\n  new_packet_mark = \"t074\"",
		"set-priority": "action = \"set-priority\"\n  new_priority = 3",
	} {
		config := func(comment, passthrough string) string {
			return providerConfig + `
resource "routeros_interface_bridge" "t074" {
  name          = "t074"
  protocol_mode = "none"
}
resource "routeros_interface_bridge_port" "t074" {
  bridge    = routeros_interface_bridge.t074.name
  interface = "ether4"
}
resource "routeros_ip_address" "t074" {
  address   = "192.0.2.74/30"
  interface = routeros_interface_bridge.t074.name
}
resource "routeros_interface_bridge_filter" "rule" {
  chain      = "output"
  out_bridge = routeros_interface_bridge.t074.name
  comment    = "` + comment + `"
  ` + action + `
  ` + passthrough + `
}
resource "routeros_interface_bridge_filter" "count" {
  chain      = "output"
  out_bridge = routeros_interface_bridge.t074.name
  action     = "passthrough"
  depends_on = [routeros_interface_bridge_filter.rule, routeros_interface_bridge_port.t074, routeros_ip_address.t074]
}
`
		}
		const yes, no = "passthrough = true", "passthrough = false"
		update := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
		}}
		for _, transport := range testNames {
			t.Run(name+"/"+transport, func(t *testing.T) {
				run := func(steps ...resource.TestStep) {
					resource.Test(t, resource.TestCase{
						PreCheck: func() {
							testAccPreCheck(t)
							testSetTransportEnv(t, transport)
						},
						ProtoV5ProviderFactories: testAccProviderFactories,
						CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
						Steps:                    steps,
					})
				}
				run(
					resource.TestStep{Config: config("a", ""), Check: passes(true)},
					// Once this sent nothing, and the plan did not show it.
					resource.TestStep{Config: config("a", no), ConfigPlanChecks: update, Check: passes(false)},
					resource.TestStep{Config: config("b", no), ConfigPlanChecks: update, Check: passes(false)},
					resource.TestStep{Config: config("b", yes), ConfigPlanChecks: update, Check: passes(true)},
					resource.TestStep{Config: config("b", no), ConfigPlanChecks: update, Check: passes(false)},
					// Nor did this.
					resource.TestStep{Config: config("b", ""), ConfigPlanChecks: update, Check: passes(true)},
				)
				run(resource.TestStep{Config: config("a", no), Check: passes(false)})
			})
		}
	}
}
