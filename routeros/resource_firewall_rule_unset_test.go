package routeros

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Removing a matcher from a firewall rule unsets it on the router. Sending an
// empty value leaves dst-port="" in the rule (upstream issue #995), and an
// empty IPv6 address is rejected.
func TestAccFirewallRuleUnsetTest(t *testing.T) {
	rules := []struct {
		resource, path, chain, action, address string
	}{
		{"routeros_ip_firewall_filter", "/ip/firewall/filter", "forward", "accept", "192.0.2.1"},
		{"routeros_ip_firewall_nat", "/ip/firewall/nat", "srcnat", "masquerade", "192.0.2.1"},
		{"routeros_ip_firewall_mangle", "/ip/firewall/mangle", "prerouting", "passthrough", "192.0.2.1"},
		{"routeros_ip_firewall_raw", "/ip/firewall/raw", "prerouting", "accept", "192.0.2.1"},
		{"routeros_ipv6_firewall_filter", "/ipv6/firewall/filter", "forward", "accept", "2001:db8::1/128"},
		{"routeros_ipv6_firewall_nat", "/ipv6/firewall/nat", "srcnat", "masquerade", "2001:db8::1/128"},
		{"routeros_ipv6_firewall_mangle", "/ipv6/firewall/mangle", "prerouting", "passthrough", "2001:db8::1/128"},
	}

	for _, r := range rules {
		for _, name := range testNames {
			t.Run(r.resource+"/"+name, func(t *testing.T) {
				address := r.resource + ".test"
				config := testAccFirewallRuleUnsetConfig(r.resource, r.chain, r.action)
				tcp := `protocol = "tcp"`

				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(r.path, r.resource),
					Steps: []resource.TestStep{
						{
							Config: config(tcp, `dst_port = ["443"]`, `src_port = ["1024-65535"]`,
								fmt.Sprintf("dst_address = %q", r.address), fmt.Sprintf("src_address = %q", r.address)),
							Check: resource.ComposeTestCheckFunc(
								testCheckSet(address, "dst_port", "443"),
								testCheckRouterFields(address, r.path, "dst-port", "src-port", "dst-address", "src-address"),
							),
						},
						{
							Config: config(tcp),
							Check:  testCheckRouterNoFields(address, r.path, "dst-port", "src-port", "dst-address", "src-address"),
						},
						{
							Config: config(tcp, `port = ["53"]`),
							Check:  testCheckRouterFields(address, r.path, "port"),
						},
						{
							Config: config(tcp),
							Check:  testCheckRouterNoFields(address, r.path, "port"),
						},
						{
							Config: config(),
							Check:  testCheckRouterNoFields(address, r.path, "protocol"),
						},
					},
				})
			})
		}
	}
}

// Interfaces of an IPv6 filter rule, and the targets of IPv4 and IPv6 NAT rules.
// A NAT rule matches one unused port: without it, dst-nat would redirect the
// test's own API and REST connections and cut the router off.
func TestAccFirewallRuleUnsetTest_interfacesNatTargets(t *testing.T) {
	cases := []struct {
		resource, path, chain, action string
		base, fields                  []string
	}{
		{"routeros_ipv6_firewall_filter", "/ipv6/firewall/filter", "forward", "accept",
			nil, []string{`in_interface = "ether1"`, `out_interface = "ether2"`}},
		{"routeros_ip_firewall_nat", "/ip/firewall/nat", "dstnat", "dst-nat",
			[]string{`protocol = "tcp"`, `dst_port = ["65000"]`, `to_addresses = "192.0.2.10"`}, []string{`to_ports = "8080"`}},
		{"routeros_ip_firewall_nat", "/ip/firewall/nat", "dstnat", "dst-nat",
			[]string{`protocol = "tcp"`, `dst_port = ["65000"]`, `to_ports = "8080"`}, []string{`to_addresses = "192.0.2.10"`}},
		{"routeros_ipv6_firewall_nat", "/ipv6/firewall/nat", "dstnat", "dst-nat",
			[]string{`protocol = "tcp"`, `dst_port = ["65000"]`, `to_address = "2001:db8::10/128"`}, []string{`to_ports = "8080"`}},
		{"routeros_ipv6_firewall_nat", "/ipv6/firewall/nat", "dstnat", "dst-nat",
			[]string{`protocol = "tcp"`, `dst_port = ["65000"]`, `to_ports = "8080"`}, []string{`to_address = "2001:db8::10/128"`}},
	}

	for _, c := range cases {
		// The RouterOS names of the fields the second step removes.
		var removed []string
		for _, f := range c.fields {
			removed = append(removed, SnakeToKebab(strings.TrimSpace(strings.SplitN(f, "=", 2)[0])))
		}

		for _, name := range testNames {
			t.Run(c.resource+"/"+strings.Join(removed, ",")+"/"+name, func(t *testing.T) {
				address := c.resource + ".test"
				config := testAccFirewallRuleUnsetConfig(c.resource, c.chain, c.action)

				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(c.path, c.resource),
					Steps: []resource.TestStep{
						{
							Config: config(append(append([]string{}, c.base...), c.fields...)...),
							Check:  testCheckRouterFields(address, c.path, removed...),
						},
						{
							Config: config(c.base...),
							Check:  testCheckRouterNoFields(address, c.path, removed...),
						},
					},
				})
			})
		}
	}
}

// An empty value written in the configuration is sent as an unset (!dst-port)
// already when the rule is added; RouterOS accepts that.
func TestAccFirewallRuleUnsetTest_emptyOnCreate(t *testing.T) {
	for _, r := range []struct{ resource, path string }{
		{"routeros_ip_firewall_filter", "/ip/firewall/filter"},
		{"routeros_ipv6_firewall_filter", "/ipv6/firewall/filter"},
	} {
		for _, name := range testNames {
			t.Run(r.resource+"/"+name, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(r.path, r.resource),
					Steps: []resource.TestStep{
						{
							Config: testAccFirewallRuleUnsetConfig(r.resource, "forward", "accept")(
								`protocol = "tcp"`, `dst_port = []`, `in_interface = ""`),
							Check: testCheckRouterNoFields(r.resource+".test", r.path, "dst-port", "in-interface"),
						},
					},
				})
			})
		}
	}
}

func testAccFirewallRuleUnsetConfig(resourceType, chain, action string) func(fields ...string) string {
	return func(fields ...string) string {
		return fmt.Sprintf(`%v
resource %q "test" {
	chain   = %q
	action  = %q
	comment = "t022-unset"
	%v
}
`, providerConfig, resourceType, chain, action, strings.Join(fields, "\n\t"))
	}
}

// testCheckRouterFields checks that the router reports the fields for the rule.
func testCheckRouterFields(address, path string, fields ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(address, path, &item)(s); err != nil {
			return err
		}
		for _, f := range fields {
			if _, ok := item[f]; !ok {
				return fmt.Errorf("%s: the router does not report %s", address, f)
			}
		}
		return nil
	}
}

// testCheckRouterNoFields checks that the fields are unset on the router, not
// set to an empty value.
func testCheckRouterNoFields(address, path string, fields ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(address, path, &item)(s); err != nil {
			return err
		}
		for _, f := range fields {
			if v, ok := item[f]; ok {
				return fmt.Errorf("%s: %s is still set on the router (%q)", address, f, v)
			}
		}
		return nil
	}
}

// The other matchers of a firewall rule: RouterOS rejects most of them empty
// ("invalid value", "ambiguous value") and keeps others as an empty matcher
// or with their value (routing-mark, tcp-flags). A removed bool or number
// matcher was sent as fragment=no or dscp=0, another matcher, and removing
// one set to 0 or false showed no change.
func TestAccFirewallRuleUnsetTest_matchers(t *testing.T) {
	rules := []struct {
		resource, path, chain, action string
	}{
		{"routeros_ip_firewall_filter", "/ip/firewall/filter", "forward", "accept"},
		{"routeros_ip_firewall_nat", "/ip/firewall/nat", "dstnat", "accept"},
		{"routeros_ip_firewall_mangle", "/ip/firewall/mangle", "prerouting", "passthrough"},
		{"routeros_ip_firewall_raw", "/ip/firewall/raw", "prerouting", "accept"},
		{"routeros_ipv6_firewall_filter", "/ipv6/firewall/filter", "forward", "accept"},
		{"routeros_ipv6_firewall_nat", "/ipv6/firewall/nat", "dstnat", "accept"},
		{"routeros_ipv6_firewall_mangle", "/ipv6/firewall/mangle", "prerouting", "passthrough"},
	}
	// Matchers in groups that RouterOS takes together; base stays in both steps.
	groups := []struct {
		name   string
		base   []string
		fields map[string]string
	}{
		{"tcp", []string{`protocol = "tcp"`}, map[string]string{
			"connection_bytes": `"1000-2000"`, "connection_mark": `"cm1"`, "connection_nat_state": `["srcnat"]`,
			"connection_rate": `"0-1000000"`, "connection_state": `["established"]`, "connection_type": `"ftp"`,
			"content": `"abc"`, "dst_address_type": `["local"]`, "dst_limit": `"10,5,dst-address"`,
			"hotspot": `["auth"]`, "in_bridge_port": `"ether1"`, "ipsec_policy": `"in,ipsec"`,
			"ipv4_options": `"any"`, "layer7_protocol": `routeros_ip_firewall_layer7_protocol.test.name`,
			"limit": `"10,5:packet"`, "nth": `"2,1"`, "packet_mark": `"pm1"`, "packet_size": `"100-200"`,
			"per_connection_classifier": `"src-address:2/0"`, "psd": `"21,3s,3,1"`, "routing_mark": `"main"`,
			"src_address_type": `["local"]`, "src_mac_address": `"00:11:22:33:44:55"`, "tcp_flags": `"syn"`,
			"tcp_mss": `"1000-1500"`, "time": `["8h-17h", "mon", "tue"]`, "tls_host": `"example.com"`,
			"ttl": `"equal:64"`, "headers": `["hop"]`, "hop_limit": `"equal:64"`,
		}},
		{"icmp", nil, map[string]string{"icmp_options": `"8:0"`}},
		{"number", nil, map[string]string{
			"dscp": "10", "fragment": "true", "ingress_priority": "1", "priority": "1", "random": "50",
		}},
		// As a number or bool, removing one set to 0 or false showed no change.
		{"zero", nil, map[string]string{
			"dscp": "0", "fragment": "false", "ingress_priority": "0", "priority": "0",
		}},
	}

	for _, r := range rules {
		s := testAccProvider.ResourcesMap[r.resource].Schema
		ipv6 := strings.HasPrefix(r.resource, "routeros_ipv6")
		for _, g := range groups {
			base := g.base
			var fields, removed []string
			for _, f := range sortedKeys(g.fields) {
				if _, ok := s[f]; !ok {
					continue
				}
				v := g.fields[f]
				if f == "icmp_options" && ipv6 {
					v = `"128:0"`
				}
				fields = append(fields, f+" = "+v)
				removed = append(removed, SnakeToKebab(f))
			}
			if len(fields) == 0 {
				continue
			}
			if g.name == "icmp" {
				base = []string{`protocol = "icmp"`}
				if ipv6 {
					base = []string{`protocol = "icmpv6"`}
				}
			}

			for _, name := range testNames {
				t.Run(r.resource+"/"+g.name+"/"+name, func(t *testing.T) {
					address := r.resource + ".test"
					rule := testAccFirewallRuleUnsetConfig(r.resource, r.chain, r.action)
					config := func(fields ...string) string {
						// layer7_protocol takes the name of a layer 7 protocol.
						return rule(fields...) + `
resource "routeros_ip_firewall_layer7_protocol" "test" {
	name   = "t022-unset-` + name + `"
	regexp = "^abc"
}
`
					}

					resource.Test(t, resource.TestCase{
						PreCheck: func() {
							testAccPreCheck(t)
							testSetTransportEnv(t, name)
						},
						ProtoV5ProviderFactories: testAccProviderFactories,
						CheckDestroy:             testCheckResourceDestroy(r.path, r.resource),
						Steps: []resource.TestStep{
							{
								Config: config(append(append([]string{}, base...), fields...)...),
								Check:  testCheckRouterFields(address, r.path, removed...),
							},
							{
								Config: config(base...),
								Check:  testCheckRouterNoFields(address, r.path, removed...),
							},
						},
					})
				})
			}
		}
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
