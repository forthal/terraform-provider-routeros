package routeros

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// planWithout checks that a plan, which has the state from before, too, has none of the secrets.
type planWithout []string

func (secrets planWithout) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	plan := *req.Plan
	plan.Config, plan.Variables = nil, nil // These are the configuration, whose default has the secret in this test.
	b, err := json.Marshal(plan)
	if err != nil {
		resp.Error = err
		return
	}
	for _, secret := range secrets {
		if strings.Contains(string(b), secret) {
			resp.Error = errors.New("the plan has a secret")
		}
	}
}

// A write-only secret reaches the router, is sent again only with another version, and is cleared with its lines.
func TestAccWriteOnlySecret(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	const menu, name, one, two, other = "/ppp/secret", "write-only", "Not-for-login-1", "Not-for-login-2", "Not-for-login-3"
	const test = "routeros_ppp_secret.test"
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			config := func(secret, lines string) string {
				return providerConfig + fmt.Sprintf(`
variable "secret" {
  type      = string
  sensitive = true
  ephemeral = true
  default   = %q
}
resource "routeros_ppp_secret" "test" {
  name = %q
  %s
}
`, secret, name, lines)
			}
			twin := func(version string) string {
				return "password_wo = var.secret\n  password_wo_version = " + version
			}
			onRouter := func(want string) resource.TestCheckFunc {
				return func(*terraform.State) error {
					got, err := testReadItem(menu, []string{"name=" + name})
					if err == nil && got["password"] != want {
						err = fmt.Errorf("the password on the router is %q, want %q", got["password"], want)
					}
					return err
				}
			}
			byHand := func() {
				c, close, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				defer close()
				item, err := testReadItem(menu, []string{"name=" + name})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := UpdateItem(&ItemId{Id, item[".id"]}, menu, MikrotikItem{"password": other}, c); err != nil {
					t.Fatal(err)
				}
			}
			checks := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
				return resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(test, action), planWithout{one, two, other}},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), planWithout{one, two, other}},
				}
			}
			noSecret := resource.ComposeTestCheckFunc(resource.TestCheckNoResourceAttr(test, "password"), resource.TestCheckNoResourceAttr(test, "password_wo"))
			version := func(want string) resource.TestCheckFunc {
				return resource.TestCheckResourceAttr(test, "password_wo_version", want)
			}
			testWithUsed(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
				Steps: []resource.TestStep{
					{Config: config(one, twin("1")), ConfigPlanChecks: checks(plancheck.ResourceActionCreate),
						Check: resource.ComposeTestCheckFunc(onRouter(one), noSecret, version("1"))},
					// Another secret with the same version is not sent, also with a change of something else.
					{Config: config(two, twin("1")+"\n  comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(onRouter(one), noSecret)},
					// Nobody sees that somebody has changed it.
					{PreConfig: byHand, Config: config(two, twin("1")+"\n  comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionNoop),
						Check: resource.ComposeTestCheckFunc(onRouter(other), noSecret)},
					{Config: config(two, twin("2")+"\n  comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(onRouter(two), noSecret, version("2"))},
					{Config: config(two, "comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(onRouter(""), noSecret, resource.TestCheckNoResourceAttr(test, "password_wo_version"))},
					// From password to its twin.
					{Config: config(two, "password = \""+other+"\""), Check: onRouter(other)},
					{Config: config(one, twin("1")), Check: resource.ComposeTestCheckFunc(onRouter(one), noSecret, version("1")),
						ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), planWithout{one, two, other}}}},
				},
			})
		})
	}
}
