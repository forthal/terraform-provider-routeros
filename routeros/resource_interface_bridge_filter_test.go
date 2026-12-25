package routeros

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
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

// testBridgeFilterPackets sends packets out of the bridge of 192.0.2.74/30, and returns how many of them each rule saw.
func testBridgeFilterPackets(c Client, rules ...string) (seen []int, err error) {
	counters := func() (packets []int, err error) {
		for _, id := range rules {
			items, err := ReadItems(&ItemId{Id, id}, "/interface/bridge/filter", c)
			if err != nil || len(*items) != 1 {
				return nil, fmt.Errorf("reading rule %s: %v, %v", id, items, err)
			}
			n, err := strconv.Atoi((*items)[0]["packets"])
			if err != nil {
				return nil, fmt.Errorf("packets of rule %s: %w", id, err)
			}
			packets = append(packets, n)
		}
		return packets, nil
	}
	before, err := counters()
	if err != nil {
		return nil, err
	}
	method := crudUnknown // The API has the command in the path.
	if c.GetTransport() == TransportREST {
		method = crudPost
	}
	// Nobody has the address: the router asks for it with ARP, which goes out of the port.
	if err := c.SendRequest(method, &URL{Path: "/ping"}, MikrotikItem{"address": "192.0.2.73", "count": "3"}, nil); err != nil {
		return nil, err
	}
	if seen, err = counters(); err != nil {
		return nil, err
	}
	for i := range seen {
		seen[i] -= before[i]
	}
	if seen[0] == 0 {
		return nil, errors.New("the first rule saw no packets, so the test shows nothing")
	}
	return seen, nil
}

// testBridgeFilterPassesOn checks whether the second rule of testBridgeFilterTraffic sees the packets of the first one.
func testBridgeFilterPassesOn(want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c, done, err := testRouterClient()
		if err != nil {
			return err
		}
		defer done()
		id := func(name string) string { return s.RootModule().Resources[name].Primary.ID }
		seen, err := testBridgeFilterPackets(c, id(testBridgeFilterRule), id("routeros_interface_bridge_filter.count"))
		if err != nil {
			return err
		}
		if (seen[1] > 0) != want {
			return fmt.Errorf("the rule saw %d packets, and the next one %d: it passes them on: %v, want %v", seen[0], seen[1], seen[1] > 0, want)
		}
		return nil
	}
}

const (
	testMarkPacket  = "action = \"mark-packet\"\n  new_packet_mark = \"t074\""
	testSetPriority = "action = \"set-priority\"\n  new_priority = 3"
)

// testBridgeFilterTraffic is a rule, and one after it that counts what the first one lets pass.
func testBridgeFilterTraffic(action, comment, passthrough string) string {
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

func testBridgeFilterTrafficCase(t *testing.T, transport string, steps ...resource.TestStep) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testSetTransportEnv(t, transport)
		},
		ProtoV5ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testCheckResourceDestroy("/interface/bridge/filter", "routeros_interface_bridge_filter"),
		Steps:                    steps,
	})
}

var testBridgeFilterUpdate = resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
	plancheck.ExpectResourceAction(testBridgeFilterRule, plancheck.ResourceActionUpdate),
}}

// passthrough of a rule reaches the router with every change of the configuration. RouterOS does not report it for
// mark-packet, so the test looks at what the rule does: it sends packets out of a bridge, and a second rule counts those
// that the first one lets pass. A rule from which it was removed does the same as one that never had it.
func TestAccBridgeFilterPassthrough(t *testing.T) {
	const yes, no = "passthrough = true", "passthrough = false"
	update, passes := testBridgeFilterUpdate, testBridgeFilterPassesOn
	for name, tt := range map[string]struct {
		action  string
		ignored bool // RouterOS does not follow a false (TestAccBridgeFilterMarkPacket).
	}{
		"mark-packet":  {testMarkPacket, true},
		"set-priority": {testSetPriority, false},
	} {
		config := func(comment, passthrough string) string {
			return testBridgeFilterTraffic(tt.action, comment, passthrough)
		}
		for _, transport := range testNames {
			t.Run(name+"/"+transport, func(t *testing.T) {
				testBridgeFilterTrafficCase(t, transport,
					resource.TestStep{Config: config("a", ""), Check: passes(true)},
					// Once this sent nothing, and the plan did not show it.
					resource.TestStep{Config: config("a", no), ConfigPlanChecks: update, Check: passes(tt.ignored)},
					resource.TestStep{Config: config("b", no), ConfigPlanChecks: update, Check: passes(tt.ignored)},
					resource.TestStep{Config: config("b", yes), ConfigPlanChecks: update, Check: passes(true)},
					resource.TestStep{Config: config("b", no), ConfigPlanChecks: update, Check: passes(tt.ignored)},
					// Nor did this.
					resource.TestStep{Config: config("b", ""), ConfigPlanChecks: update, Check: passes(true)},
				)
				testBridgeFilterTrafficCase(t, transport, resource.TestStep{Config: config("a", no), Check: passes(tt.ignored)})
			})
		}
	}
}

// RouterOS takes passthrough with the actions that have no use for it, too: a rule that changes to one of them and loses
// the line, and one that has it from the start. A no from before does not come back with a later action.
func TestAccBridgeFilterPassthroughOtherActions(t *testing.T) {
	const no, drop, accept = "passthrough = false", `action = "drop"`, `action = "accept"`
	config, update, passes := testBridgeFilterTraffic, testBridgeFilterUpdate, testBridgeFilterPassesOn
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testBridgeFilterTrafficCase(t, transport,
				resource.TestStep{Config: config(testMarkPacket, "a", no), Check: passes(true)},
				resource.TestStep{Config: config(drop, "a", ""), ConfigPlanChecks: update, Check: passes(false)},
				resource.TestStep{Config: config(testSetPriority, "a", ""), ConfigPlanChecks: update, Check: passes(true)},
				resource.TestStep{Config: config(testSetPriority, "a", no), ConfigPlanChecks: update, Check: passes(false)},
				resource.TestStep{Config: config(accept, "a", ""), ConfigPlanChecks: update, Check: passes(false)},
				resource.TestStep{Config: config(testSetPriority, "a", ""), ConfigPlanChecks: update, Check: passes(true)},
			)
			testBridgeFilterTrafficCase(t, transport,
				resource.TestStep{Config: config(accept, "a", no), Check: passes(false)},
				resource.TestStep{Config: config(accept, "b", no), ConfigPlanChecks: update, Check: passes(false)},
				resource.TestStep{Config: config(accept, "b", ""), ConfigPlanChecks: update, Check: passes(false)},
			)
		})
	}
}

// RouterOS takes passthrough=no for mark-packet and passes the packet on all the same, however the rule got it. It keeps
// the value, though: with another action the rule follows it. Measured on 7.24.8, 7.25.3 and 7.26rc4. When this fails on
// a new release, look at warnIgnoredPassthrough, the description of passthrough and its rule in clearingWays.
func TestAccBridgeFilterMarkPacket(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	const path = "/interface/bridge/filter"
	prio := MikrotikItem{"action": "set-priority", "new-priority": "1"}
	no, off, on := MikrotikItem{"passthrough": "no"}, MikrotikItem{"disabled": "yes"}, MikrotikItem{"disabled": "no"}
	testWithClients(t, func(t *testing.T, c Client) {
		testAddItem(t, c, "/interface/bridge", MikrotikItem{"name": "t074", "protocol-mode": "none"})
		testAddItem(t, c, "/interface/bridge/port", MikrotikItem{"bridge": "t074", "interface": "ether4"})
		testAddItem(t, c, "/ip/address", MikrotikItem{"address": "192.0.2.74/30", "interface": "t074"})
		for _, tt := range []struct {
			name     string
			with     MikrotikItem   // of the new rule
			sets     []MikrotikItem // one after the other
			moved    bool
			next     MikrotikItem // a rule between it and the one that counts
			reported string
			passes   bool
		}{
			{name: "new", with: no, passes: true},
			{name: "set", sets: []MikrotikItem{no}, passes: true},
			{name: "new, disabled and enabled", with: no, sets: []MikrotikItem{off, on}, passes: true},
			{name: "set, disabled and enabled", sets: []MikrotikItem{no, off, on}, passes: true},
			{name: "set while disabled", sets: []MikrotikItem{off, no, on}, passes: true},
			{name: "new, moved", with: no, moved: true, passes: true},
			{name: "set, moved", sets: []MikrotikItem{no}, moved: true, passes: true},
			// What the documentation says to do instead.
			{name: "accept after it", next: MikrotikItem{"action": "accept"}},
			{name: "no, then another action", with: no, sets: []MikrotikItem{prio}, reported: "false"},
			{name: "no, then drop, then another action", with: no, sets: []MikrotikItem{{"action": "drop"}, prio}, reported: "false"},
			// What the provider sends when the line is removed. A no does not come back then.
			{name: "yes, then another action", with: no, sets: []MikrotikItem{{"passthrough": "yes"}, prio}, reported: "true", passes: true},
			{name: "drop with yes", with: no, sets: []MikrotikItem{{"action": "drop", "passthrough": "yes"}}},
			{name: "drop with yes, then another action", with: no, reported: "true", passes: true,
				sets: []MikrotikItem{{"action": "drop", "passthrough": "yes"}, prio}},
			{name: "accept with no", with: MikrotikItem{"action": "accept", "passthrough": "no"}},
			// The test sees a no that RouterOS follows.
			{name: "set-priority", with: MikrotikItem{"action": "set-priority", "new-priority": "1", "passthrough": "no"}, reported: "false"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				add := func(items ...MikrotikItem) string {
					rule := MikrotikItem{"chain": "output", "out-bridge": "t074"}
					for _, item := range items {
						maps.Copy(rule, item)
					}
					return testAddItem(t, c, path, rule)
				}
				mark := MikrotikItem{"action": "mark-packet", "new-packet-mark": "t074"}
				if tt.with["action"] != "" {
					mark = nil
				}
				id := add(mark, tt.with)
				if tt.next != nil {
					add(tt.next)
				}
				counter := add(MikrotikItem{"action": "passthrough"})
				for _, item := range tt.sets {
					if _, err := UpdateItem(&ItemId{Id, id}, path, maps.Clone(item), c); err != nil {
						t.Fatalf("setting %v: %v", item, err)
					}
				}
				if tt.moved { // Behind the one that counts, and back.
					move := path
					if c.GetTransport() == TransportREST {
						move += "/move"
					}
					for _, rules := range [][2]string{{counter, id}, {id, counter}} {
						if err := c.SendRequest(crudMove, &URL{Path: move}, MikrotikItem{"numbers": rules[0], "destination": rules[1]}, nil); err != nil {
							t.Fatal(err)
						}
					}
				}
				items, err := ReadItems(&ItemId{Id, id}, path, c)
				if err != nil || len(*items) != 1 {
					t.Fatalf("reading the rule: %v, %v", items, err)
				}
				if got := (*items)[0]["passthrough"]; got != tt.reported {
					t.Errorf("RouterOS reports passthrough %q, want %q", got, tt.reported)
				}
				seen, err := testBridgeFilterPackets(c, id, counter)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("MEASURED: the rule saw %d packets, and the one that counts %d", seen[0], seen[1])
				if passes := seen[1] > 0; passes != tt.passes {
					t.Errorf("the rule passes the packets on: %v, want %v", passes, tt.passes)
				}
			})
		}
	})
}

// A passthrough = false that is no longer in the configuration, with a state from 2.17.0 or from an import: the first apply
// clears it, with a warning, also when nothing else changes. An import has none for mark-packet, as RouterOS does not
// report it: the plan shows nothing, and the value stays.
func TestBridgeFilterPassthroughFirstApply(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path, name = "/interface/bridge/filter", "routeros_interface_bridge_filter"
	f := testFakeRouter(t, &lifecycleRun{})
	config := func(action, comment, passthrough string) string {
		return "resource \"" + name + "\" \"test\" {\n  chain = \"forward\"\n  comment = \"" + comment + "\"\n  " + action + "\n  " + passthrough + "\n}\n"
	}
	const no, removal, warning = "passthrough = false", "- passthrough = false -> null",
		"Warning: Not in the configuration, and cleared on the router: passthrough"
	for _, tt := range []struct {
		action   string
		imported bool
		shown    bool // The state has the false.
	}{
		{testSetPriority, false, true},
		{testSetPriority, true, true},
		{testMarkPacket, false, true},
		{testMarkPacket, true, false},
	} {
		for _, comment := range []string{"a", "b"} { // Alone, and with another change.
			f.menus[path], f.hides = nil, nil
			if tt.action == testMarkPacket {
				f.hides = map[string]string{"passthrough": "no"}
			}
			tf := testTerraform{t, t.TempDir()}
			tf.run(released, config(tt.action, "a", no), "apply -auto-approve")
			if tt.imported {
				tf = testTerraform{t, t.TempDir()}
				tf.run(NewProviderServer, config(tt.action, "a", ""), "import "+name+".test "+f.menus[path][0][".id"])
			} else {
				tf.contains(tf.run(NewProviderServer, config(tt.action, "a", no), "plan"), "No changes", "!cleared on the router")
			}
			out := tf.run(NewProviderServer, config(tt.action, comment, ""), "apply -auto-approve")
			onRouter := "no"
			switch {
			case tt.shown:
				onRouter = "yes"
				tf.contains(out, warning, removal, "1 changed")
			case comment == "a":
				tf.contains(out, "No changes", "!Warning", "!passthrough")
			default:
				tf.contains(out, "1 changed", "!Warning", "!passthrough")
			}
			if item := f.menus[path][0]; item["passthrough"] != onRouter || item["comment"] != comment {
				t.Errorf("%+v, comment %q: %v on the router, want passthrough=%s", tt, comment, item, onRouter)
			}
			tf.contains(tf.run(NewProviderServer, config(tt.action, comment, ""), "plan"), "No changes", "!Warning")
		}
	}
}

// The same on RouterOS, with the release itself. What the rule does shows whether the value arrived, for mark-packet
// after a change of the action.
func TestAccBridgeFilterPassthroughFirstApply(t *testing.T) {
	// The provider under test takes the Registry address of the release.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	const no, path = "passthrough = false", "/interface/bridge/filter"
	config, passes := testBridgeFilterTraffic, testBridgeFilterPassesOn
	for name, action := range map[string]string{"mark-packet": testMarkPacket, "set-priority": testSetPriority} {
		for _, comment := range []string{"a", "b"} { // Alone, and with another change.
			for _, transport := range testNames {
				t.Run(name+"/"+comment+"/"+transport, func(t *testing.T) {
					resource.Test(t, resource.TestCase{
						PreCheck: func() {
							testAccPreCheck(t)
							testSetTransportEnv(t, transport)
						},
						CheckDestroy: testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
						Steps: []resource.TestStep{
							{
								ExternalProviders: map[string]resource.ExternalProvider{
									"routeros": {Source: "forthal/routeros", VersionConstraint: testAccUnrecordedRelease},
								},
								Config: config(action, "a", no),
								Check: resource.ComposeTestCheckFunc(passes(action == testMarkPacket),
									resource.TestCheckResourceAttr(testBridgeFilterRule, "passthrough", "false")),
							},
							{
								ProtoV5ProviderFactories: testAccProviderFactories,
								Config:                   config(action, comment, ""),
								ConfigPlanChecks:         testBridgeFilterUpdate,
								Check: resource.ComposeTestCheckFunc(passes(true),
									resource.TestCheckNoResourceAttr(testBridgeFilterRule, "passthrough")),
							},
							testAccStepNoChange(config(action, comment, "")),
							{ProtoV5ProviderFactories: testAccProviderFactories, Config: config(testSetPriority, comment, ""), Check: passes(true)},
						},
					})
				})
			}
		}
	}
}

func TestAccBridgeFilterPassthroughImport(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	const path = "/interface/bridge/filter"
	for _, comment := range []string{"a", "b"} { // Alone, and with another change.
		t.Run(comment, func(t *testing.T) {
			testWithClients(t, func(t *testing.T, c Client) {
				testAddItem(t, c, "/interface/bridge", MikrotikItem{"name": "t074", "protocol-mode": "none"})
				rule := MikrotikItem{"chain": "output", "out-bridge": "t074", "comment": "a", "action": "set-priority", "new-priority": "3", "passthrough": "no"}
				res, err := CreateItem(t.Context(), rule, path, c)
				if err != nil {
					t.Fatal(err)
				}
				id := res.GetID(Id)
				t.Cleanup(func() { _ = DeleteItem(&ItemId{Id, id}, path, c) }) // Only there if the test failed.
				config := func(comment string) string {
					return providerConfig + `
resource "routeros_interface_bridge_filter" "rule" {
  chain      = "output"
  out_bridge = "t074"
  comment    = "` + comment + `"
  ` + testSetPriority + `
}
`
				}
				resource.Test(t, resource.TestCase{
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_filter"),
					Steps: []resource.TestStep{
						{
							Config: config("a"), ResourceName: testBridgeFilterRule, ImportState: true, ImportStateId: id, ImportStatePersist: true,
							ImportStateCheck: func(states []*terraform.InstanceState) error {
								if got := states[0].Attributes["passthrough"]; got != "false" {
									return fmt.Errorf("the import has passthrough %q", got)
								}
								return nil
							},
						},
						{
							Config: config(comment), ConfigPlanChecks: testBridgeFilterUpdate,
							Check: resource.ComposeTestCheckFunc(testCheckRouterItemAttr(testBridgeFilterRule, path, "passthrough", "true"),
								resource.TestCheckNoResourceAttr(testBridgeFilterRule, "passthrough")),
						},
						{
							Config:           config(comment),
							ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
						},
					},
				})
			})
		})
	}
}

// The warning about a false that RouterOS ignores, and only then.
func TestBridgeFilterPassthroughWarning(t *testing.T) {
	r := Provider().ResourcesMap["routeros_interface_bridge_filter"]
	mark, no := cty.StringVal("mark-packet"), cty.False
	for name, tt := range map[string]struct {
		action, passthrough cty.Value
		want                bool
	}{
		"ignored":             {mark, no, true},
		"true":                {mark, cty.True, false},
		"not configured":      {mark, cty.NullVal(cty.Bool), false},
		"not known yet":       {mark, cty.UnknownVal(cty.Bool), false},
		"action not known":    {cty.UnknownVal(cty.String), no, false},
		"no action":           {cty.NullVal(cty.String), no, false},
		"RouterOS follows it": {cty.StringVal("set-priority"), no, false},
	} {
		var resp schema.ValidateResourceConfigFuncResponse
		for _, f := range r.ValidateRawResourceConfigFuncs {
			f(t.Context(), schema.ValidateResourceConfigFuncRequest{
				RawConfig: rawConfigFor(r, map[string]cty.Value{"action": tt.action, "passthrough": tt.passthrough})}, &resp)
		}
		if resp.Diagnostics.HasError() || len(resp.Diagnostics) > 1 || (len(resp.Diagnostics) == 1) != tt.want {
			t.Errorf("%s: %v, want a warning: %v", name, resp.Diagnostics, tt.want)
		}
	}
}
