package routeros

import (
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testUserManagerUserGroup = "routeros_user_manager_user_group.test"

func testAccUserManagerUserGroupConfig(attrs string) string {
	return providerConfig + `
resource "routeros_user_manager_user_group" "test" {
  name = "t035"
  ` + attrs + `
}
`
}

// The methods of releases before 7.26. Each step also checks that the next plan
// is empty.
func TestAccUserManagerUserGroupTest_innerOuterAuths(t *testing.T) {
	const path = "/user-manager/user/group"
	router := func(inner, outer string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr(testUserManagerUserGroup, path, "inner-auths", inner),
			testCheckRouterItemAttr(testUserManagerUserGroup, path, "outer-auths", outer))
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if testCheckMinVersion(t, "7.26") {
				t.Skip("RouterOS 7.26 has allowed-auth-methods and offered-eap-methods instead")
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy(path, "routeros_user_manager_user_group"),
				Steps: []resource.TestStep{
					{
						Config: testAccUserManagerUserGroupConfig(`inner_auths = ["ttls-pap", "peap-mschap2"]
  outer_auths = ["pap", "eap-ttls", "eap-peap"]`),
						Check: router("ttls-pap,peap-mschap2", "pap,eap-ttls,eap-peap"),
					},
					{
						ResourceName:      testUserManagerUserGroup,
						ImportState:       true,
						ImportStateVerify: true,
					},
					{
						Config: testAccUserManagerUserGroupConfig(`inner_auths = ["ttls-chap"]
  outer_auths = ["eap-ttls"]`),
						Check: router("ttls-chap", "eap-ttls"),
					},
					{
						Config: testAccUserManagerUserGroupConfig(`outer_auths = ["pap"]`),
						Check:  router("", "pap"),
					},
				},
			})
		})
	}
}

func TestAccUserManagerUserGroupTest_authMethods(t *testing.T) {
	const path = "/user-manager/user/group"
	router := func(allowed, offered string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr(testUserManagerUserGroup, path, "allowed-auth-methods", allowed),
			testCheckRouterItemAttr(testUserManagerUserGroup, path, "offered-eap-methods", offered))
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if !testCheckMinVersion(t, "7.26") {
				t.Skip("allowed_auth_methods and offered_eap_methods need RouterOS 7.26")
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy(path, "routeros_user_manager_user_group"),
				Steps: []resource.TestStep{
					{
						Config: testAccUserManagerUserGroupConfig(`allowed_auth_methods = ["pap", "eap-ttls-pap"]
  offered_eap_methods  = ["ttls"]`),
						Check: router("pap,eap-ttls-pap", "ttls"),
					},
					{
						ResourceName:      testUserManagerUserGroup,
						ImportState:       true,
						ImportStateVerify: true,
					},
					{
						Config: testAccUserManagerUserGroupConfig(`allowed_auth_methods = ["eap-tls"]
  offered_eap_methods  = ["tls"]`),
						Check: router("eap-tls", "tls"),
					},
					// Left out, they stay (ADR-0003, rule 8).
					{
						Config: testAccUserManagerUserGroupConfig(`comment = "t035"`),
						Check:  router("eap-tls", "tls"),
					},
					{
						Config: testAccUserManagerUserGroupConfig(`allowed_auth_methods = []
  offered_eap_methods  = []`),
						Check: router("", ""),
					},
				},
			})
		})
	}
}

// The methods of RouterOS 7.26 that are left out stay, and are not sent. An
// older release refuses them in the plan.
func TestUserManagerUserGroupAuthMethods(t *testing.T) {
	staticTestSetVersion(t)
	RouterOSVersion = "7.26"
	const name = "routeros_user_manager_user_group"
	router := MikrotikItem{".id": "*1", "name": "g", "comment": "new", "allowed-auth-methods": "pap,eap-ttls-pap",
		"offered-eap-methods": "ttls"}
	d := ResourceUserManagerUserGroup().TestResourceData()
	if diags := MikrotikResourceDataToTerraform(maps.Clone(router), ResourceUserManagerUserGroup().Schema, d); len(diags) > 0 {
		t.Errorf("read: %v", diags)
	}
	prior := map[string]string{"id": "*1", "name": "g", "comment": "old", "allowed_auth_methods": "pap,eap-ttls-pap",
		"offered_eap_methods": "ttls"}
	client := &queueTypeTestClient{item: router}
	sent, after := testApplySent(t, name, prior, map[string]string{"name": "g", "comment": "new"}, client)
	for _, field := range []string{"allowed-auth-methods", "offered-eap-methods"} {
		if v, ok := sent[field]; ok {
			t.Errorf("%s = %q was sent", field, v)
		}
	}
	if after["allowed_auth_methods"].LengthInt() != 2 || after["offered_eap_methods"].LengthInt() != 1 {
		t.Errorf("after the update: %#v, %#v", after["allowed_auth_methods"], after["offered_eap_methods"])
	}

	RouterOSVersion = "7.25.3"
	plan := testPlanValues(t, name, nil, map[string]string{"name": "g", "allowed_auth_methods": "pap"}, client)
	if len(plan.Diagnostics) != 1 || !strings.Contains(plan.Diagnostics[0].Summary+plan.Diagnostics[0].Detail, "7.26") {
		t.Errorf("plan on 7.25.3: %v", plan.Diagnostics)
	}
}
