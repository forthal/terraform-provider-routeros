package routeros

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testIpIpsecPolicy = "routeros_ip_ipsec_policy.policy"

func TestAccIpIpsecPolicyTest_basic(t *testing.T) {
	// t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/ipsec/policy", "routeros_ip_ipsec_policy"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpIpsecPolicyConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpIpsecPolicy),
							resource.TestCheckResourceAttr(testIpIpsecPolicy, "dst_address", "0.0.0.0/0"),
							resource.TestCheckResourceAttr(testIpIpsecPolicy, "group", "test-group-p"),
							resource.TestCheckResourceAttr(testIpIpsecPolicy, "proposal", "default"),
							resource.TestCheckResourceAttr(testIpIpsecPolicy, "src_address", "0.0.0.0/0"),
							resource.TestCheckResourceAttr(testIpIpsecPolicy, "template", "true"),
						),
					},
					{
						Config:        testAccIpIpsecPolicyConfig(),
						ResourceName:  testIpIpsecPolicy,
						ImportStateId: `group=test-group-p`,
						ImportState:   true,
						ImportStateCheck: func(states []*terraform.InstanceState) error {
							if len(states) != 1 {
								return fmt.Errorf("more than 1 states received, only one expected")
							}
							return nil
						},
					},
				},
			})

		})
	}
}

func testAccIpIpsecPolicyConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_ip_ipsec_policy_group" "group-for-policy" {
  name = "test-group-p"
}

resource "routeros_ip_ipsec_policy" "policy" {
  dst_address = "0.0.0.0/0"
  group       = routeros_ip_ipsec_policy_group.group-for-policy.name
  proposal    = "default"
  src_address = "0.0.0.0/0"
  template    = true
}
`, providerConfig)
}

// RouterOS 7.25+ can report active-interface for an enabled policy whose group has an interface. The test routers did so
// for the first such policy, also with active=no, and not any more once it was removed and added again, over both APIs
// (7.25.3 and 7.26rc4). That the field comes and goes is no change in the plan, and no error as one that the provider
// does not know.
func TestIpsecPolicyActiveInterface(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if os.Getenv(resource.EnvTfAcc) != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	t.Setenv("ROS_STRICT_SCHEMA", "1")
	const menu, name = "/ip/ipsec/policy", "routeros_ip_ipsec_policy.test"
	f := testFakeRouter(t, &lifecycleRun{})
	shows := func(on string) func() {
		return func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			item := f.menus[menu][0]
			if delete(item, "active-interface"); on != "" {
				item["active-interface"] = on
			}
		}
	}
	f.broken = func(_, path string, sent MikrotikItem) bool { // a disabled policy has none
		if strings.HasPrefix(path, menu) && sent[KeyDisabled] == "yes" && len(f.menus[menu]) > 0 {
			delete(f.menus[menu][0], "active-interface")
		}
		return false
	}
	config := func(args string) string {
		return providerConfig + `
resource "routeros_ip_ipsec_policy" "test" {
  src_address = "198.51.100.0/25"
  dst_address = "198.51.100.128/25"
  ` + args + `
}`
	}
	is := func(on string) resource.TestCheckFunc {
		return func(s *terraform.State) error { // the state has null at first, and "" once a value is gone
			if got := s.RootModule().Resources[name].Primary.Attributes["active_interface"]; got != on {
				return fmt.Errorf("active_interface is %q, want %q", got, on)
			}
			return nil
		}
	}
	step := func(before func(), args, on string, action plancheck.ResourceActionType) resource.TestStep {
		return resource.TestStep{PreConfig: before, Config: config(args), Check: is(on),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, action)}}}
	}
	const none, update = plancheck.ResourceActionNoop, plancheck.ResourceActionUpdate
	testUnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			step(nil, "", "", plancheck.ResourceActionCreate),
			step(shows("xfrm1"), "", "xfrm1", none),
			step(shows("xfrm2"), "", "xfrm2", none),
			step(nil, `level = "unique"`, "xfrm2", update), // with the value in the state
			step(shows(""), `level = "unique"`, "", none),
			step(shows("xfrm1"), `level = "require"`, "xfrm1", update), // with none in the state
			step(nil, `disabled = true`, "", update),                   // it goes with the change itself
		},
	})
}
