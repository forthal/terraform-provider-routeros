package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// testAccUnrecordedRelease is the last release that does not record in the state
// what the configuration has.
const testAccUnrecordedRelease = "2.17.0"

// firstApplySteps creates items with a release from before the record of what is
// configured, takes arguments out of the configuration, and updates the provider
// at once: what can be cleared is, and the rest stays, without an error.
func firstApplySteps() []resource.TestStep {
	const pool, user = "routeros_ip_pool.first_apply", "routeros_system_user.first_apply"
	config := func(poolArgs, userArgs string) string {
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
`
	}
	all := config("  comment   = \"by the release\"\n  next_pool = \"first-apply-next\"", "  address = [\"192.0.2.0/24\"]\n  comment = \"by the release\"")
	left := config("", "")
	stays := testCheckRouterItemAttr(user, "/user", "address", "192.0.2.0/24")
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
			}},
			Check: resource.ComposeTestCheckFunc(
				testCheckRouterItemAttr(pool, "/ip/pool", "comment", ""),
				resource.TestCheckNoResourceAttr(pool, "next_pool"),
				testCheckRouterItemAttr(user, "/user", "comment", ""),
				stays, // Not measured, so the provider does not clear it.
				resource.TestCheckNoResourceAttr(user, "address.#"),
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
