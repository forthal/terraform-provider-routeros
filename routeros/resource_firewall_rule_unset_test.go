package routeros

import (
	"fmt"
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
					ProviderFactories: testAccProviderFactories,
					CheckDestroy:      testCheckResourceDestroy(r.path, r.resource),
					Steps: []resource.TestStep{
						{
							Config: config(tcp, `dst_port = "443"`, `src_port = "1024-65535"`,
								fmt.Sprintf("dst_address = %q", r.address), fmt.Sprintf("src_address = %q", r.address)),
							Check: resource.ComposeTestCheckFunc(
								resource.TestCheckResourceAttr(address, "dst_port", "443"),
								testCheckRouterFields(address, r.path, "dst-port", "src-port", "dst-address", "src-address"),
							),
						},
						{
							Config: config(tcp),
							Check:  testCheckRouterNoFields(address, r.path, "dst-port", "src-port", "dst-address", "src-address"),
						},
						{
							Config: config(tcp, `port = "53"`),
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
			[]string{`protocol = "tcp"`, `dst_port = "65000"`, `to_addresses = "192.0.2.10"`}, []string{`to_ports = "8080"`}},
		{"routeros_ip_firewall_nat", "/ip/firewall/nat", "dstnat", "dst-nat",
			[]string{`protocol = "tcp"`, `dst_port = "65000"`, `to_ports = "8080"`}, []string{`to_addresses = "192.0.2.10"`}},
		{"routeros_ipv6_firewall_nat", "/ipv6/firewall/nat", "dstnat", "dst-nat",
			[]string{`protocol = "tcp"`, `dst_port = "65000"`, `to_address = "2001:db8::10/128"`}, []string{`to_ports = "8080"`}},
		{"routeros_ipv6_firewall_nat", "/ipv6/firewall/nat", "dstnat", "dst-nat",
			[]string{`protocol = "tcp"`, `dst_port = "65000"`, `to_ports = "8080"`}, []string{`to_address = "2001:db8::10/128"`}},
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
					ProviderFactories: testAccProviderFactories,
					CheckDestroy:      testCheckResourceDestroy(c.path, c.resource),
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
					ProviderFactories: testAccProviderFactories,
					CheckDestroy:      testCheckResourceDestroy(r.path, r.resource),
					Steps: []resource.TestStep{
						{
							Config: testAccFirewallRuleUnsetConfig(r.resource, "forward", "accept")(
								`protocol = "tcp"`, `dst_port = ""`, `in_interface = ""`),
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
