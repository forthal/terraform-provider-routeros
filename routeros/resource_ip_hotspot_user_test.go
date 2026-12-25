package routeros

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testIpHotspotUser = "routeros_ip_hotspot_user.test"

func TestAccIpHotspotUserTest_basic(t *testing.T) {
	// t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/hotspot/user", "routeros_ip_hotspot_user"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpHotspotUserConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpHotspotUser),
							resource.TestCheckResourceAttr(testIpHotspotUser, "name", "user-1"),
							resource.TestCheckResourceAttr(testIpHotspotUser, "profile", "default"),
						),
					},
				},
			})

		})
	}
}

func testAccIpHotspotUserConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_ip_hotspot_user" "test" {
  name = "user-1"
}
`, providerConfig)
}

// The secret of the one-time passwords with a login that sees it, and with one
// that does not: left out, the user keeps it, as the second factor would
// otherwise go without a word.
func TestAccIpHotspotUserTest_otpSecret(t *testing.T) {
	const path, first, second = "/ip/hotspot/user", "JBSWY3DPEHPK3PXP", "MFRGGZDFMZTWQ2LK"
	config := func(attrs string) string {
		return fmt.Sprintf(`%v
resource "routeros_ip_hotspot_user" "test" {
  name = "t035"
  %s
}
`, providerConfig, attrs)
	}
	for _, name := range testNames {
		for _, hidden := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/hidden=%v", name, hidden), func(t *testing.T) {
				if os.Getenv(resource.EnvTfAcc) == "" {
					t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
				}
				testRequireTestRouter(t)
				testSetTransportEnv(t, name)
				c, closeClient, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(closeClient)
				if hidden {
					testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
				}
				var id string
				// check compares the router, with the login of the tests, which sees the secret, and the state.
				check := func(router, state string) resource.TestCheckFunc {
					return func(s *terraform.State) error {
						item := s.RootModule().Resources[testIpHotspotUser].Primary
						id = item.ID
						res, err := ReadItems(&ItemId{Id, id}, path, c)
						if err != nil || len(*res) != 1 {
							return fmt.Errorf("%v, %d items", err, len(*res))
						}
						if got := (*res)[0]["otp-secret"]; got != router {
							return fmt.Errorf("another secret on the router (empty: %v)", got == "")
						}
						if got := item.Attributes["otp_secret"]; got != state {
							return fmt.Errorf("another secret in the state (empty: %v, asterisks: %v)", got == "", got == hiddenSecret)
						}
						return nil
					}
				}
				outside := func(secret string) func() {
					return func() {
						if _, err := UpdateItem(&ItemId{Id, id}, path, MikrotikItem{"otp-secret": secret}, c); err != nil {
							t.Fatal(err)
						}
					}
				}
				seen := func(secret string) string {
					if hidden {
						return ""
					}
					return secret
				}
				noop := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
				resource.Test(t, resource.TestCase{
					PreCheck:                 func() { testAccPreCheck(t) },
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, "routeros_ip_hotspot_user"),
					Steps: []resource.TestStep{
						// Each step also ends with a plan that has to be empty.
						{Config: config(""), Check: check("", "")},
						// Set outside Terraform: no change, and an update leaves it.
						{PreConfig: outside(first), Config: config(""), ConfigPlanChecks: noop},
						{Config: config(`comment = "a"`), Check: check(first, seen(first))},
						{Config: config(`otp_secret = "` + second + `"`), Check: check(second, second)},
						{Config: config("comment = \"b\"\n  otp_secret = \"" + second + `"`), Check: check(second, second)},
						// Removed outside Terraform: the plan sets it again.
						{PreConfig: outside(""), Config: config(`otp_secret = "` + second + `"`), Check: check(second, second)},
						// Left out, it stays.
						{Config: config(`comment = "c"`), Check: check(second, second)},
						{Config: config(`otp_secret = ""`), Check: check("", "")},
					},
				})
			})
		}
	}
}
