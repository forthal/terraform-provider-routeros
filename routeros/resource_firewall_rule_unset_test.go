package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Removing a port or an address from a firewall rule unsets it on the router.
// Sending an empty value leaves dst-port="" in the rule (upstream issue #995),
// and an empty IPv6 address is rejected.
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
				config := func(fields ...string) string {
					return fmt.Sprintf(`%v
resource %q "test" {
	chain    = %q
	action   = %q
	protocol = "tcp"
	comment  = "t022-unset"
	%v
}
`, providerConfig, r.resource, r.chain, r.action, strings.Join(fields, "\n\t"))
				}

				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProviderFactories: testAccProviderFactories,
					CheckDestroy:      testCheckResourceDestroy(r.path, r.resource),
					Steps: []resource.TestStep{
						{
							Config: config(`dst_port = "443"`, `src_port = "1024-65535"`,
								fmt.Sprintf("dst_address = %q", r.address), fmt.Sprintf("src_address = %q", r.address)),
							Check: resource.ComposeTestCheckFunc(
								resource.TestCheckResourceAttr(address, "dst_port", "443"),
								testCheckRouterFields(address, r.path, "dst-port", "src-port", "dst-address", "src-address"),
							),
						},
						{
							Config: config(),
							Check:  testCheckRouterNoFields(address, r.path, "dst-port", "src-port", "dst-address", "src-address"),
						},
						{
							Config: config(`port = "53"`),
							Check:  testCheckRouterFields(address, r.path, "port"),
						},
						{
							Config: config(),
							Check:  testCheckRouterNoFields(address, r.path, "port"),
						},
					},
				})
			})
		}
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
