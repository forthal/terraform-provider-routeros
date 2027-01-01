package routeros

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// zeroWord is an attribute that takes 0, which RouterOS reads back as word (measured
// on 7.24.8, 7.25.3 and 7.26rc4). other is another value, as RouterOS shows it.
type zeroWord struct {
	resource, attribute, word, other string
	time                             bool   // there are more zeros than 0
	removed                          bool   // left out, it goes back to its Default; else the router keeps the value
	recorded                         bool   // as removed, where the provider knows that the line was there
	notShown                         bool   // RouterOS leaves it out of the reply after a 0, so the state keeps the 0: word is 0
	cleared                          bool   // left out, the router has no value any more
	found                            string // the value of a new router, where the 0 is another one: the last step writes it
}

// zeroWordGroup has resources that one router can have together, with what each needs next to its zeroWord.
type zeroWordGroup struct {
	name, pkg string
	words     []zeroWord
	bodies    map[string]string // by resource
}

var zeroWordGroups = []zeroWordGroup{
	{name: "routeros", words: []zeroWord{
		{resource: "routeros_interface_bonding", attribute: "arp_timeout", word: "auto", other: "10s", time: true},
		{resource: "routeros_interface_bridge", attribute: "arp_timeout", word: "auto", other: "10s", time: true, recorded: true},
		{resource: "routeros_interface_eoip", attribute: "arp_timeout", word: "auto", other: "10s", time: true, recorded: true},
		{resource: "routeros_interface_macvlan", attribute: "arp_timeout", word: "auto", other: "10s", time: true, recorded: true},
		{resource: "routeros_interface_vlan", attribute: "arp_timeout", word: "auto", other: "10s", time: true, recorded: true},
		{resource: "routeros_interface_vrrp", attribute: "arp_timeout", word: "auto", other: "10s", time: true},
		{resource: "routeros_interface_vxlan", attribute: "arp_timeout", word: "auto", other: "10s", time: true, recorded: true},
		{resource: "routeros_ip_dhcp_relay", attribute: "delay_threshold", word: "none", other: "10s", time: true},
		{resource: "routeros_ip_hotspot", attribute: "login_timeout", word: "none", other: "10s", time: true},
		{resource: "routeros_ip_hotspot_user_profile", attribute: "idle_timeout", word: "none", other: "10s", time: true},
		{resource: "routeros_ipv6_dhcp_relay", attribute: "delay_threshold", word: "none", other: "10s", time: true},
		{resource: "routeros_ip_dhcp_server_alert", attribute: "alert_timeout", word: "none", other: "10s", time: true},
	}, bodies: map[string]string{
		"routeros_interface_bonding":       `name = "zero-bonding"` + "\n" + `slaves = ["ether3", "ether4"]`,
		"routeros_interface_bridge":        `name = "zero-bridge"`,
		"routeros_interface_eoip":          `name = "zero-eoip"` + "\n" + `remote_address = "192.0.2.1"` + "\n" + `tunnel_id = 68`,
		"routeros_interface_macvlan":       `name = "zero-macvlan"` + "\n" + `interface = "ether2"`,
		"routeros_interface_vlan":          `name = "zero-vlan"` + "\n" + `vlan_id = 68` + "\n" + zeroWordBridge,
		"routeros_interface_vrrp":          `name = "zero-vrrp"` + "\n" + zeroWordBridge,
		"routeros_interface_vxlan":         `name = "zero-vxlan"` + "\n" + `vni = 68`,
		"routeros_ip_dhcp_relay":           `name = "zero"` + "\n" + `dhcp_server = ["192.0.2.1"]` + "\n" + zeroWordBridge,
		"routeros_ip_hotspot":              `name = "zero"` + "\n" + `disabled = true` + "\n" + zeroWordBridge,
		"routeros_ip_hotspot_user_profile": `name = "zero"`,
		"routeros_ip_dhcp_server_alert":    `disabled = true` + "\n" + zeroWordBridge,
		"routeros_ipv6_dhcp_relay":         `name = "zero"` + "\n" + `dhcp_server = ["2001:db8::1"]` + "\n" + zeroWordBridge,
	}},
	{name: "firewall", words: []zeroWord{
		{resource: "routeros_ip_firewall_filter", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true},
		{resource: "routeros_ip_firewall_mangle", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true, removed: true},
		{resource: "routeros_ip_firewall_nat", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true},
		{resource: "routeros_ip_firewall_raw", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true},
		{resource: "routeros_ipv6_firewall_filter", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true},
		{resource: "routeros_ipv6_firewall_mangle", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true},
		{resource: "routeros_ipv6_firewall_nat", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true},
		{resource: "routeros_ipv6_firewall_raw", attribute: "address_list_timeout", word: "none-dynamic", other: "10s", time: true},
	}, bodies: map[string]string{
		"routeros_ip_firewall_filter":   zeroWordRule,
		"routeros_ip_firewall_mangle":   zeroWordRule,
		"routeros_ip_firewall_nat":      zeroWordRule,
		"routeros_ip_firewall_raw":      zeroWordRule,
		"routeros_ipv6_firewall_filter": zeroWordRule,
		"routeros_ipv6_firewall_mangle": zeroWordRule,
		"routeros_ipv6_firewall_nat":    zeroWordRule,
		"routeros_ipv6_firewall_raw":    zeroWordRule,
	}},
	{name: "e-mail", words: []zeroWord{
		{resource: "routeros_tool_email", attribute: "port", word: "0", other: "2525", notShown: true, found: "25"},
	}},
	{name: "dhcp-server", words: []zeroWord{
		{resource: "routeros_ip_dhcp_server_config", attribute: "store_leases_disk", word: "immediately", other: "10s", time: true, found: "5m"},
	}},
	{name: "wifi", words: []zeroWord{
		{resource: "routeros_wifi_steering", attribute: "transition_time", word: "immediate", other: "10s", time: true, cleared: true},
	}, bodies: map[string]string{
		"routeros_wifi_steering": `name = "zero"`,
	}},
	{name: "wireless", pkg: "wireless", words: []zeroWord{
		{resource: "routeros_capsman_aaa", attribute: "interim_update", word: "disabled", other: "10s", time: true},
		{resource: "routeros_capsman_aaa", attribute: "mac_caching", word: "disabled", other: "10s", time: true},
		{resource: "routeros_capsman_interface", attribute: "arp_timeout", word: "auto", other: "10s", time: true},
		{resource: "routeros_interface_wireless_security_profiles", attribute: "radius_mac_caching",
			word: "disabled", other: "10s", time: true},
	}, bodies: map[string]string{
		"routeros_capsman_interface":                    `name = "zero"` + "\n" + `radio_mac = "02:00:00:00:68:02"`,
		"routeros_interface_wireless_security_profiles": `name = "zero"`,
	}},
	{name: "user-manager", pkg: "user-manager", words: []zeroWord{
		{resource: "routeros_user_manager_attribute", attribute: "vendor_id", word: "standard", other: "Cisco", removed: true},
		{resource: "routeros_user_manager_limitation", attribute: "reset_counters_interval",
			word: "disabled", other: "10s", time: true, removed: true},
		{resource: "routeros_user_manager_limitation", attribute: "reset_counters_start_time",
			word: "1970-01-01 00:00:00", other: "2030-01-01 00:00:00", removed: true},
	}, bodies: map[string]string{
		"routeros_user_manager_attribute":  `name = "zero"` + "\n" + `type_id = 244`,
		"routeros_user_manager_limitation": `name = "zero"`,
	}},
}

// A rule in a chain of its own, which no packet reaches. RouterOS shows the timeout only
// with an action that adds to a list.
const zeroWordRule = `chain = "zero"
disabled = true
action = "add-dst-to-address-list"
address_list = "zero"`

const zeroWordBridge = `interface = routeros_interface_bridge.zero.name`

// zeroWordSettings are the menus without items.
var zeroWordSettings = []string{"/caps-man/aaa", "/ip/dhcp-server/config", "/tool/e-mail"}

func (z zeroWord) path() string {
	path, _ := testAccProvider.ResourcesMap[z.resource].Schema[MetaResourcePath].Default.(string)
	return path
}

func (z zeroWord) argument() string { return strings.ReplaceAll(z.attribute, "_", "-") }

// check looks at the value on the router. It tells an empty one from one that is not there.
func (z zeroWord) check(want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if slices.Contains(zeroWordSettings, z.path()) { // without a query, as the provider reads them
			c, err := testProviderClient()
			if err != nil {
				return err
			}
			items, err := ReadItems(nil, z.path(), c)
			if err != nil {
				return err
			}
			if len(*items) != 1 {
				return fmt.Errorf("%s: %d items, want the settings", z.path(), len(*items))
			}
			item = (*items)[0]
		} else if err := testCheckResourceExists(z.resource+".zero", z.path(), &item)(s); err != nil {
			return err
		}
		got, reported := item[z.argument()]
		if z.notShown && want == z.word {
			if reported {
				return fmt.Errorf("%s: RouterOS reports %s = %q, want none", z.path(), z.argument(), got)
			}
			return nil
		}
		if got != want {
			return fmt.Errorf("%s: RouterOS reports %s = %q (in the reply: %v), want %q", z.path(), z.argument(), got, reported, want)
		}
		return nil
	}
}

func zeroIsNone(path, attribute string) bool {
	return slices.ContainsFunc(zeroWordGroups, func(g zeroWordGroup) bool {
		return slices.ContainsFunc(g.words, func(z zeroWord) bool {
			return z.path() == path && z.attribute == attribute && z.word == "none"
		})
	})
}

// config gives each attribute a value, or leaves it out where that is empty.
func (g zeroWordGroup) config(value func(zeroWord) string) string {
	b := map[string][]string{}
	for _, z := range g.words {
		if len(b[z.resource]) == 0 {
			b[z.resource] = []string{g.bodies[z.resource]}
		}
		if v := value(z); v != "" {
			b[z.resource] = append(b[z.resource], fmt.Sprintf("%s = %q", z.attribute, v))
		}
	}
	out := providerConfig
	for _, z := range g.words {
		if lines, ok := b[z.resource]; ok {
			out += fmt.Sprintf("resource %q \"zero\" {\n%s\n}\n", z.resource, strings.Join(lines, "\n"))
			delete(b, z.resource)
		}
	}
	return out
}

// steps write 0, another value, nothing, and 0 again. The plan after each apply has to be
// empty, which resource.Test looks at itself. The last 0 is what a new router has in the
// settings of CAPsMAN; where it is not (found), one more step writes that value.
func (g zeroWordGroup) steps() []resource.TestStep {
	step := func(value, shown func(zeroWord) string) resource.TestStep {
		var checks []resource.TestCheckFunc
		for _, z := range g.words {
			checks = append(checks, z.check(shown(z)))
		}
		return resource.TestStep{Config: g.config(value), Check: resource.ComposeAggregateTestCheckFunc(checks...)}
	}
	zero := func(zeroWord) string { return "0" }
	word := func(z zeroWord) string { return z.word }
	other := func(z zeroWord) string { return z.other }
	steps := []resource.TestStep{
		step(zero, word),
		step(other, other),
		step(func(zeroWord) string { return "" }, func(z zeroWord) string {
			switch {
			case z.cleared:
				return ""
			case z.removed || z.recorded:
				return z.word
			}
			return z.other
		}),
		step(other, other),
		step(zero, word),
	}
	if slices.ContainsFunc(g.words, func(z zeroWord) bool { return z.found != "" }) {
		found := func(z zeroWord) string { return cmp.Or(z.found, "0") }
		steps = append(steps, step(found, func(z zeroWord) string { return cmp.Or(z.found, z.word) }))
	}
	return steps
}

func (g zeroWordGroup) destroyed(s *terraform.State) error {
	for _, z := range g.words {
		if slices.Contains(zeroWordSettings, z.path()) {
			continue
		}
		if err := testCheckResourceDestroy(z.path(), z.resource)(s); err != nil {
			return err
		}
	}
	return nil
}

// RouterOS reads a 0 back as a word, which is no change, and any other value is one.
func TestAccZeroReadAsWord(t *testing.T) {
	for _, g := range zeroWordGroups {
		for _, name := range testNames {
			t.Run(g.name+" "+name, func(t *testing.T) {
				if g.name == "dhcp-server" { // The Defaults of the resource go to the router, too.
					testRestoreItem(t, "/ip/dhcp-server/config", nil, "accounting", "interim-update", "radius-password", "store-leases-disk")
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						c, closeClient, err := testRouterClient()
						if err != nil {
							t.Fatal(err)
						}
						defer closeClient()
						(&lifecycleRun{lifecycle: lifecycle{needs: needs{pkg: g.pkg}}}).require(t, c)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             g.destroyed,
					Steps:                    g.steps(),
				})
			})
		}
	}
}

// The same on a router that makes the word of 0, and keeps any other value as it is.
func TestZeroReadAsWord(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	for _, g := range zeroWordGroups {
		t.Run(g.name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{})
			for _, path := range zeroWordSettings {
				f.settings[path], f.menus[path] = true, []MikrotikItem{{}}
			}
			f.broken = func(_, path string, item MikrotikItem) bool {
				for _, z := range g.words {
					rest, ok := strings.CutPrefix(path, z.path())
					if !ok || rest != "" && rest != "/set" && !strings.HasPrefix(rest, "/*") || item[z.argument()] != "0" {
						continue
					}
					item[z.argument()] = z.word
					if z.notShown {
						delete(item, z.argument())
						item["!"+z.argument()] = ""
					}
				}
				return false
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             g.destroyed,
				Steps:                    g.steps(),
			})
		})
	}
}

// The plan of each attribute, also of the resources with an arp_timeout that nobody has
// measured with 0: they share the attribute.
func TestZeroReadAsWordPlan(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	var words []zeroWord
	for _, g := range zeroWordGroups {
		words = append(words, g.words...)
	}
	// These have an arp_timeout of their own: the one of /ip/settings is a time only, the
	// one of a wireless card has not been measured with 0.
	own := []string{"routeros_ip_settings", "routeros_interface_wireless"}
	for name, r := range provider.ResourcesMap {
		if slices.Contains(own, name) || slices.ContainsFunc(words, func(z zeroWord) bool { return z.resource == name }) {
			continue
		}
		if s := r.Schema["arp_timeout"]; s != nil && s.Optional {
			words = append(words, zeroWord{resource: name, attribute: "arp_timeout", word: "auto", other: "10s", time: true})
		}
	}
	for _, z := range words {
		r := provider.ResourcesMap[z.resource]
		ty := r.CoreConfigSchema().ImpliedType()
		check := func(router string, config, want cty.Value) {
			t.Helper()
			state := nullAttributes(ty)
			state["id"], state[z.attribute] = cty.StringVal("*1"), cty.StringVal(router)
			if got := planAttribute(t, server, z.resource, ty, cty.ObjectVal(state), z.attribute, config); !got.RawEquals(want) {
				t.Errorf("%s: %s = %q on the router, configuration %#v: planned %#v, want %#v",
					z.resource, z.attribute, router, config, got, want)
			}
		}
		text := cty.StringVal
		zeros := []string{"0"}
		if z.time {
			zeros = append(zeros, "0s", "00:00:00")
		}
		for _, zero := range zeros {
			check(z.word, text(zero), text(z.word))
			check(z.other, text(zero), text(zero))
		}
		if z.notShown {
			check("25", text("0"), text("0")) // the port of a new router
		}
		check(z.word, text(z.word), text(z.word))
		check(z.word, text(z.other), text(z.other))
		check(z.other, text(z.word), text(z.word))
		if z.cleared {
			continue // the lifecycle test has the removal
		}
		left := text(z.other)
		if z.removed {
			left = text(z.word)
		}
		check(z.other, cty.NullVal(cty.String), left)
		check(z.word, cty.NullVal(cty.String), text(z.word))
	}
}
