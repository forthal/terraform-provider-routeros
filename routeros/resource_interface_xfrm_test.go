package routeros

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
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

// Turning an interface on again is a new one, turning it off is not.
func TestXfrmReplacedToTurnOn(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		off      string // in the state
		disabled cty.Value
		comment  string
		want     bool
	}{
		"turned on":            {"true", cty.False, "a", true},
		"perhaps turned on":    {"true", cty.UnknownVal(cty.Bool), "a", true},
		"turned off":           {"false", cty.True, "a", false},
		"perhaps turned off":   {"false", cty.UnknownVal(cty.Bool), "b", false},
		"off, another comment": {"true", cty.True, "b", false},
		"off, without a line":  {"true", cty.NullVal(cty.Bool), "b", false},
		"on, another comment":  {"false", cty.False, "b", false},
	} {
		diff, err := staticTestDiff(ResourceInterfaceXfrm(), &sdkterraform.InstanceState{ID: "*1", Attributes: map[string]string{
			"id": "*1", "name": "a", "disabled": tt.off, "comment": "a"}},
			map[string]cty.Value{"name": cty.StringVal("a"), "disabled": tt.disabled, "comment": cty.StringVal(tt.comment)})
		if err != nil || diff == nil || diff.RequiresNew() != tt.want {
			t.Errorf("%s: the plan is %v with error %v, want a new interface: %v", name, diff, err, tt.want)
		}
	}
}

// The answer of RouterOS is the same for a policy and for an interface that only a restart frees: the error names both.
func TestXfrmInUse(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceInterfaceXfrm()
	state := func() *sdkterraform.InstanceState {
		return &sdkterraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "name": "a", "disabled": "false"}}
	}
	for text, explained := range map[string]bool{
		"from RouterOS device: failure: interface is currently in use":                                                                                            true,
		"PATCH 'https://192.0.2.1/rest/interface/xfrm/*1' returned response code: 400, message: 'Bad Request', details: 'failure: interface is currently in use'": true,
		"from RouterOS device: failure: already have interface with name a":                                                                                       false,
	} {
		for what, apply := range map[string]func(Client) (*sdkterraform.InstanceState, diag.Diagnostics){
			"turned off": func(c Client) (*sdkterraform.InstanceState, diag.Diagnostics) {
				return staticTestApplyTo(t, r, state(), map[string]cty.Value{"name": cty.StringVal("a"), "disabled": cty.True}, c)
			},
			"removed": func(c Client) (*sdkterraform.InstanceState, diag.Diagnostics) {
				return r.Apply(t.Context(), state(), &sdkterraform.InstanceDiff{Destroy: true}, c)
			},
		} {
			after, diags := apply(&staticTestClient{fail: errors.New(text), items: []MikrotikItem{{".id": "*1", "name": "a", "disabled": "false"}}})
			if len(diags) != 1 || diags[0].Summary != text || after == nil || after.ID != "*1" {
				t.Fatalf("%s: %v with the state %v, want the answer %s", what, diags, after, text)
			}
			for _, part := range []string{"Remove the policy first", "restart the router"} {
				if strings.Contains(diags[0].Detail, part) != explained {
					t.Errorf("%s, %s: the detail is %q, want %q in it: %v", what, text, diags[0].Detail, part, explained)
				}
			}
		}
	}
}

// RouterOS lets go of an interface that went off and on, twice and with a policy group, also at the end. In place it would
// refuse the second time to turn it off, and to remove it.
func TestAccInterfaceXfrmTurnedOn(t *testing.T) {
	const xfrm = "routeros_interface_xfrm.test"
	step := func(disabled bool, action plancheck.ResourceActionType) resource.TestStep {
		return resource.TestStep{
			Config: providerConfig + fmt.Sprintf(`
resource "routeros_interface_xfrm" "test" {
  name     = "lifecycle-xfrm"
  disabled = %v
}

resource "routeros_ip_ipsec_policy_group" "test" {
  name = "lifecycle-xfrm"
  # The name of the interface stays, and RouterOS shows a number for one that was replaced.
  interface = routeros_interface_xfrm.test.name
  lifecycle {
    replace_triggered_by = [routeros_interface_xfrm.test.id]
  }
}
`, disabled),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(xfrm, action)}},
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(xfrm, "disabled", strconv.FormatBool(disabled)),
				resource.TestCheckResourceAttr("routeros_ip_ipsec_policy_group.test", "interface", "lifecycle-xfrm"),
			),
		}
	}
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
				CheckDestroy:             testCheckResourceDestroy("/interface/xfrm", "routeros_interface_xfrm"),
				Steps: []resource.TestStep{
					step(false, plancheck.ResourceActionCreate),
					step(true, plancheck.ResourceActionUpdate),
					step(false, plancheck.ResourceActionDestroyBeforeCreate),
					step(true, plancheck.ResourceActionUpdate),
					step(false, plancheck.ResourceActionDestroyBeforeCreate),
				},
			})
		})
	}
}

// The parts of the example: an interface, the policy group that belongs to it, and what puts a policy there. Another MTU
// replaces the interface, and the group then names one that is gone, until the next apply. The policy goes with the
// interface (replace_triggered_by): with a peer that is not passive, RouterOS 7.25.3 and 7.26rc4 refused to remove the
// interface under the first such policy after a start (interface is currently in use).
//
// The peer is passive here. With one that connects, 9 of 12 routers stopped to answer for a minute in one of 16 rounds,
// when the test removed the policy and the identity at the end, and none of 6 with a passive one.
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
  passive       = true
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
  lifecycle {
    replace_triggered_by = [routeros_interface_xfrm.test.id]
  }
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
