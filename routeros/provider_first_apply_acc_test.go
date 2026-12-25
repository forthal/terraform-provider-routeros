package routeros

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccUnrecordedRelease is the last release that does not record in the state
// what the configuration has.
const testAccUnrecordedRelease = "2.17.0"

// firstApplySteps creates items with a release from before the record of what is
// configured, takes arguments out of the configuration, and updates the provider
// at once: what can be cleared is, and the rest stays, without an error.
func firstApplySteps() []resource.TestStep {
	const pool, user, rule, dns = "routeros_ip_pool.first_apply", "routeros_system_user.first_apply", "routeros_ip_firewall_filter.first_apply", "routeros_ip_dns_forwarders.first_apply"
	const loopback, prefix = "routeros_ipv6_address.first_apply_128", "routeros_ipv6_address.first_apply_64"
	config := func(poolArgs, userArgs, ruleArgs, dnsArgs, prefixArgs string) string {
		return providerConfig + `
resource "routeros_ip_pool" "first_apply_next" {
  name   = "first-apply-next"
  ranges = ["192.0.2.129-192.0.2.190"]
}

resource "routeros_ip_pool" "first_apply" {
  name   = "first-apply"
  ranges = ["192.0.2.1-192.0.2.62"]
` + poolArgs + `
  depends_on = [routeros_ip_pool.first_apply_next]
}

resource "routeros_system_user" "first_apply" {
  name     = "first-apply"
  group    = "read"
  password = "first-Apply-1"
` + userArgs + `
}

resource "routeros_ip_firewall_filter" "first_apply" {
  chain    = "first-apply"
  action   = "reject"
  disabled = true
` + ruleArgs + `
}

resource "routeros_ip_dns_forwarders" "first_apply" {
  name        = "first-apply"
  dns_servers = ["192.0.2.53"]
` + dnsArgs + `
}

resource "routeros_interface_bridge" "first_apply" {
  name = "first-apply"
}

resource "routeros_ipv6_address" "first_apply_128" {
  interface = routeros_interface_bridge.first_apply.name
  address   = "2001:db8:75::1/128"
}

resource "routeros_ipv6_address" "first_apply_64" {
  interface = routeros_interface_bridge.first_apply.name
  address   = "2001:db8:76::1/64"
` + prefixArgs + `
}
`
	}
	all := config("  comment   = \"by the release\"\n  next_pool = \"first-apply-next\"", "  address = [\"192.0.2.0/24\"]\n  comment = \"by the release\"",
		"  reject_with = \"icmp-admin-prohibited\"\n  comment     = \"by the release\"",
		"  verify_doh_cert = false", "  advertise = false")
	left := config("", "", "", "", "")
	return []resource.TestStep{
		{
			ExternalProviders: map[string]resource.ExternalProvider{
				"routeros": {Source: "forthal/routeros", VersionConstraint: testAccUnrecordedRelease},
			},
			Config: all,
		},
		{
			ProtoV5ProviderFactories: testAccProviderFactories,
			Config:                   left,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(pool, plancheck.ResourceActionUpdate),
				plancheck.ExpectResourceAction(user, plancheck.ResourceActionUpdate),
				plancheck.ExpectResourceAction(rule, plancheck.ResourceActionUpdate),
				plancheck.ExpectResourceAction(dns, plancheck.ResourceActionUpdate),
				// RouterOS has a false for a /128 by itself.
				plancheck.ExpectResourceAction(loopback, plancheck.ResourceActionNoop),
				plancheck.ExpectResourceAction(prefix, plancheck.ResourceActionUpdate),
			}},
			Check: resource.ComposeTestCheckFunc(
				testCheckRouterItemAttr(pool, "/ip/pool", "comment", ""),
				resource.TestCheckNoResourceAttr(pool, "next_pool"),
				testCheckRouterItemAttr(user, "/user", "comment", ""),
				testCheckRouterItemAttr(user, "/user", "address", ""),
				testCheckRouterItemAttr(rule, "/ip/firewall/filter", "comment", ""),
				// The action needs it, so the provider does not clear it.
				testCheckRouterItemAttr(rule, "/ip/firewall/filter", "reject-with", "icmp-admin-prohibited"),
				resource.TestCheckNoResourceAttr(rule, "reject_with"),
				// Its default is yes, so the false is a value, and not one that the router lacks.
				func(s *terraform.State) error {
					var item MikrotikItem
					if err := testCheckResourceExists(dns, "/ip/dns/forwarders", &item)(s); err != nil {
						return err
					}
					if got := item["verify-doh-cert"]; !slices.Contains([]string{"", "yes", "true"}, got) {
						return fmt.Errorf("%s: RouterOS reports verify-doh-cert = %q after the apply", dns, got)
					}
					return nil
				},
				resource.TestCheckNoResourceAttr(dns, "verify_doh_cert"),
				testCheckRouterItemAttr(loopback, "/ipv6/address", "advertise", "false"),
				testCheckRouterItemAttr(prefix, "/ipv6/address", "advertise", "true"),
				resource.TestCheckNoResourceAttr(prefix, "advertise"),
			),
		},
		testAccStepNoChange(left),
		{
			ProtoV5ProviderFactories: testAccProviderFactories,
			Config:                   all,
			Check:                    resource.TestCheckResourceAttr(pool, "next_pool", "first-apply-next"),
		},
	}
}

func TestAccFirstApply(t *testing.T) {
	// The provider under test takes the Registry address of the release.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				CheckDestroy: testCheckResourceDestroy("/ip/pool", "routeros_ip_pool"),
				Steps:        firstApplySteps(),
			})
		})
	}
}

// A false, 0, "" or [] that is new in the configuration reaches the router,
// which has another value that the state does not show.
func TestAccZeroValues(t *testing.T) {
	type item struct {
		address, path, args, zero string
		field, value              string   // set by hand
		sent                      []string // what the router can report after the apply, "" is nothing
	}
	items := []item{
		{"routeros_system_script.zero_value", "/system/script", "name = \"zero-value\"\nsource = \"\"", "dont_require_permissions = false",
			"dont-require-permissions", "yes", []string{"false"}},
		{"routeros_queue_simple.zero_value", "/queue/simple", "name = \"zero-value\"\ntarget = [\"192.0.2.1/32\"]\ntotal_max_limit = 2000000\ndisabled = true", "total_limit_at = 0",
			"total-limit-at", "1000000", []string{"", "0"}},
		{"routeros_ip_dhcp_server_network.zero_text", "/ip/dhcp-server/network", `address = "192.0.2.0/25"`, `domain = ""`,
			"domain", "example.com", []string{""}},
		{"routeros_ip_dhcp_server_network.zero_list", "/ip/dhcp-server/network", `address = "192.0.2.128/25"`, `dns_server = []`,
			"dns-server", "192.0.2.53", []string{""}},
	}
	config := func(zero bool) string {
		c := providerConfig
		for _, i := range items {
			resourceType, name, _ := strings.Cut(i.address, ".")
			c += fmt.Sprintf("\nresource %q %q {\n%s\n", resourceType, name, i.args)
			if zero {
				c += i.zero + "\n"
			}
			c += "}\n"
		}
		return c
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			ids := map[string]string{}
			byHand := func() {
				c, closeClient, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				defer closeClient()
				for _, i := range items {
					if _, err := UpdateItem(&ItemId{Id, ids[i.address]}, i.path, MikrotikItem{i.field: i.value}, c); err != nil {
						t.Fatalf("%s: %v", i.address, err)
					}
					// Otherwise the check after the apply is no proof that the apply wrote something.
					res, err := ReadItems(&ItemId{Id, ids[i.address]}, i.path, c)
					if err != nil || len(*res) != 1 {
						t.Fatalf("%s: %v", i.address, err)
					}
					if got := (*res)[0][i.field]; !sameAsWritten(got, i.value) {
						t.Fatalf("%s: RouterOS reports %s = %q, set by hand to %q", i.address, i.field, got, i.value)
					}
				}
			}
			var changed []plancheck.PlanCheck
			var sent []resource.TestCheckFunc
			for _, i := range items {
				changed = append(changed, plancheck.ExpectResourceAction(i.address, plancheck.ResourceActionUpdate))
				sent = append(sent, func(s *terraform.State) error {
					var item MikrotikItem
					if err := testCheckResourceExists(i.address, i.path, &item)(s); err != nil {
						return err
					}
					if got := item[i.field]; !slices.Contains(i.sent, got) {
						return fmt.Errorf("%s: RouterOS reports %s = %q after the apply, want one of %q", i.address, i.field, got, i.sent)
					}
					return nil
				})
			}
			written := func() resource.TestStep {
				return resource.TestStep{PreConfig: byHand, Config: config(true), Check: resource.ComposeAggregateTestCheckFunc(sent...),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: changed}}
			}
			empty := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/simple", "routeros_queue_simple"),
				Steps: []resource.TestStep{
					{Config: config(false), Check: func(s *terraform.State) error {
						for _, i := range items {
							ids[i.address] = s.RootModule().Resources[i.address].Primary.ID
						}
						return nil
					}},
					{PreConfig: byHand, Config: config(false), ConfigPlanChecks: empty}, // Not in the configuration.
					written(), // New in the configuration.
					{Config: config(true), ConfigPlanChecks: empty},
					written(), // There already, and changed on the router.
				},
			})
		})
	}
}
