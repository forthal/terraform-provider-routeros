package routeros

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// RouterOS does not let go of an interface whose MTU was changed, so each change of it is a new interface, also the
// removal from the configuration. Another name or comment is not.
func TestXfrmReplacedForMtu(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		mtu     cty.Value
		comment string
		want    bool
	}{
		"another mtu":     {cty.NumberIntVal(1300), "a", true},
		"mtu left out":    {cty.NullVal(cty.Number), "a", true},
		"another comment": {cty.NumberIntVal(1280), "b", false},
	} {
		diff, err := staticTestDiff(ResourceInterfaceXfrm(), &sdkterraform.InstanceState{ID: "*1", Attributes: map[string]string{
			"id": "*1", "name": "a", "mtu": "1280", "comment": "a"}},
			map[string]cty.Value{"name": cty.StringVal("a"), "mtu": tt.mtu, "comment": cty.StringVal(tt.comment)})
		if err != nil || diff == nil || diff.RequiresNew() != tt.want {
			t.Errorf("%s: the plan is %v with error %v, want a new interface: %v", name, diff, err, tt.want)
		}
	}
}

// The parts of the example: an interface, the policy group that belongs to it, and what puts a policy there. Another MTU
// replaces the interface, and the group then names one that is gone, until the next apply.
func TestAccInterfaceXfrmPolicyGroup(t *testing.T) {
	const group, policy = "routeros_ip_ipsec_policy_group.test", "routeros_ip_ipsec_policy.test"
	config := func(mtu int, of string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_interface_xfrm" "test" {
  name = "lifecycle-xfrm"
  mtu  = %d
}

resource "routeros_ip_ipsec_policy_group" "test" {
  name = "lifecycle-xfrm"
  %s
}

resource "routeros_ip_ipsec_peer" "test" {
  name          = "lifecycle-xfrm"
  address       = "192.0.2.10/32"
  exchange_mode = "ike2"
}

resource "routeros_ip_ipsec_identity" "test" {
  peer                  = routeros_ip_ipsec_peer.test.name
  auth_method           = "pre-shared-key"
  secret                = "lifecycle-secret"
  generate_policy       = "port-strict"
  policy_template_group = routeros_ip_ipsec_policy_group.test.name
}

resource "routeros_ip_ipsec_policy" "test" {
  peer        = routeros_ip_ipsec_peer.test.name
  group       = routeros_ip_ipsec_policy_group.test.name
  tunnel      = true
  src_address = "198.51.100.0/25"
  dst_address = "198.51.100.128/25"
}

resource "routeros_ip_route" "test" {
  dst_address = "198.51.100.128/25"
  gateway     = routeros_interface_xfrm.test.name
}
`, mtu, of)
	}
	const of = "interface = routeros_interface_xfrm.test.name"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					if !testCheckMinVersion(t, "7.25") {
						t.Skip("no /interface/xfrm before RouterOS 7.25")
					}
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/ipsec/policy/group", "routeros_ip_ipsec_policy_group"),
				Steps: []resource.TestStep{
					{Config: config(1400, of), Check: resource.TestCheckResourceAttr(group, "interface", "lifecycle-xfrm")},
					// RouterOS does not always report one (TestIpsecPolicyActiveInterface).
					{RefreshState: true, Check: resource.TestMatchResourceAttr(policy, "active_interface", regexp.MustCompile("^(lifecycle-xfrm)?$"))},
					{ResourceName: group, ImportState: true, ImportStateVerify: true},
					{Config: config(1300, of), ExpectNonEmptyPlan: true},
					{Config: config(1300, of), Check: resource.TestCheckResourceAttr(group, "interface", "lifecycle-xfrm"),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(group, plancheck.ResourceActionUpdate)}}},
					{Config: config(1300, ""), Check: resource.TestCheckNoResourceAttr(group, "interface")},
					{RefreshState: true, Check: resource.TestMatchResourceAttr(policy, "active_interface", regexp.MustCompile("^$"))},
				},
			})
		})
	}
}
