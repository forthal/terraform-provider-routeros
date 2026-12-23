package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var blackholeRoutes = []struct{ resource, path, dst, gateway string }{
	{"routeros_ip_route", "/ip/route", "198.51.100.0/24", "192.0.2.1"},
	{"routeros_ipv6_route", "/ipv6/route", "2001:db8:35::/64", "2001:db8::1"},
}

// testCheckBlackhole checks whether the router has the route as a blackhole. It reports the flag without a value.
func testCheckBlackhole(address, path string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(address, path, &item)(s); err != nil {
			return err
		}
		if _, ok := item["blackhole"]; ok != want {
			return fmt.Errorf("%s: blackhole on the router: %v, want %v", address, ok, want)
		}
		return nil
	}
}

// Up to 2.12.0 blackhole = true showed a change in every plan, false made the route a blackhole, too, and a removal
// did nothing. Each step also checks that the plan after it is empty.
func TestAccRouteBlackhole(t *testing.T) {
	for _, r := range blackholeRoutes {
		address := r.resource + ".test"
		config := func(comment, blackhole string) string {
			return fmt.Sprintf("%s\nresource %q \"test\" {\n  dst_address = %q\n  gateway = %q\n  disabled = true\n  comment = %q\n  %s\n}\n",
				providerConfig, r.resource, r.dst, r.gateway, comment, blackhole)
		}
		is := func(want bool) resource.TestCheckFunc { return testCheckBlackhole(address, r.path, want) }
		update := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
		}}
		for _, transport := range testNames {
			t.Run(r.resource+"/"+transport, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, transport)
					},
					ProviderFactories: testAccProviderFactories,
					CheckDestroy:      testCheckResourceDestroy(r.path, r.resource),
					Steps: []resource.TestStep{
						{Config: config("a", "blackhole = true"), Check: is(true)},
						{Config: config("b", "blackhole = true"), Check: is(true)},
						{Config: config("b", "blackhole = false"), ConfigPlanChecks: update, Check: is(false)},
						{Config: config("c", "blackhole = false"), Check: is(false)},
						{Config: config("c", "blackhole = true"), ConfigPlanChecks: update, Check: is(true)},
						{Config: config("c", ""), ConfigPlanChecks: update, Check: is(false)},
						{Config: config("d", ""), Check: is(false)},
						// Not a blackhole from the start.
						{Config: config("d", "blackhole = false"), Taint: []string{address}, Check: is(false)},
					},
				})
			})
		}
	}
}

// A route that an older provider created with false is a blackhole, and the plan shows that it will not be one.
func TestAccRouteBlackholeFromRelease(t *testing.T) {
	// As in testAccStateUpgradeFromRelease.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	for _, r := range blackholeRoutes {
		address := r.resource + ".test"
		config := func(blackhole bool) string {
			return fmt.Sprintf("%s\nresource %q \"test\" {\n  dst_address = %q\n  gateway = %q\n  disabled = true\n  blackhole = %v\n}\n",
				providerConfig, r.resource, r.dst, r.gateway, blackhole)
		}
		release := func(blackhole bool) resource.TestStep {
			return resource.TestStep{
				ExternalProviders: map[string]resource.ExternalProvider{
					"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
				},
				Config:             config(blackhole),
				ExpectNonEmptyPlan: blackhole,
			}
		}
		now := func(blackhole bool, plan plancheck.PlanCheck) resource.TestStep {
			return resource.TestStep{
				ProviderFactories: testAccProviderFactories,
				Config:            config(blackhole),
				ConfigPlanChecks:  resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plan}},
				Check:             testCheckBlackhole(address, r.path, blackhole),
			}
		}
		for _, transport := range testNames {
			t.Run(r.resource+"/"+transport, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, transport)
					},
					CheckDestroy: testCheckResourceDestroy(r.path, r.resource),
					Steps: []resource.TestStep{
						release(true),
						now(true, plancheck.ExpectEmptyPlan()),
						release(false),
						now(false, plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)),
					},
				})
			})
		}
	}
}
