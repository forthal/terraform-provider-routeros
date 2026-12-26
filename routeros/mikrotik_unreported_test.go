package routeros

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// RouterOS takes a comment in these menus and does not report it. The state keeps
// that of the configuration, so the plan is empty after an apply and shows a change
// of the configuration only.
func TestUnreportedComment(t *testing.T) {
	if os.Getenv("TF_ACC") != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	const menu, name = "/ip/ipsec/policy/group", "routeros_ip_ipsec_policy_group.test"
	f := testFakeRouter(t, &lifecycleRun{})
	f.hides = map[string]string{KeyComment: "*"}
	step := func(comment, sent string, action plancheck.ResourceActionType) resource.TestStep {
		return resource.TestStep{
			Config: providerConfig + fmt.Sprintf(`
resource "routeros_ip_ipsec_policy_group" "test" {
  name = "lifecycle"
  %s
}`, comment),
			// The test itself fails for a plan after the apply that is not empty.
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, action)}},
			Check: func(*terraform.State) error {
				if got := f.menus[menu][0][KeyComment]; got != sent {
					return fmt.Errorf("the router has the comment %q, want %q", got, sent)
				}
				return nil
			},
		}
	}
	testUnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			step(`comment = "one"`, "one", plancheck.ResourceActionCreate),
			step(`comment = "two"`, "two", plancheck.ResourceActionUpdate),
			step("", "", plancheck.ResourceActionUpdate),
		},
	})
}
