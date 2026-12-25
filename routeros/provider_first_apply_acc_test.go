package routeros

import (
	"fmt"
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
	const pool, user, rule = "routeros_ip_pool.first_apply", "routeros_system_user.first_apply", "routeros_ip_firewall_filter.first_apply"
	config := func(poolArgs, userArgs, ruleArgs string) string {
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
`
	}
	all := config("  comment   = \"by the release\"\n  next_pool = \"first-apply-next\"", "  address = [\"192.0.2.0/24\"]\n  comment = \"by the release\"",
		"  reject_with = \"icmp-admin-prohibited\"\n  comment     = \"by the release\"")
	left := config("", "", "")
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
		field, value, sent        string // value is set by hand, and sent is on the router after the apply
	}
	items := []item{
		{"routeros_system_script.zero_value", "/system/script", "name = \"zero-value\"\nsource = \"\"", "dont_require_permissions = false",
			"dont-require-permissions", "yes", "false"},
		{"routeros_queue_simple.zero_value", "/queue/simple", "name = \"zero-value\"\ntarget = [\"192.0.2.1/32\"]\ntotal_max_limit = 2000000\ndisabled = true", "total_limit_at = 0",
			"total-limit-at", "1000000", "0"},
		{"routeros_ip_dhcp_server_network.zero_text", "/ip/dhcp-server/network", `address = "192.0.2.0/25"`, `domain = ""`,
			"domain", "example.com", ""},
		{"routeros_ip_dhcp_server_network.zero_list", "/ip/dhcp-server/network", `address = "192.0.2.128/25"`, `dns_server = []`,
			"dns-server", "192.0.2.53", ""},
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
				}
			}
			var changed []plancheck.PlanCheck
			var sent []resource.TestCheckFunc
			for _, i := range items {
				changed = append(changed, plancheck.ExpectResourceAction(i.address, plancheck.ResourceActionUpdate))
				sent = append(sent, testCheckRouterItemAttr(i.address, i.path, i.field, i.sent))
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
