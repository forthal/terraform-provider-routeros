package routeros

import (
	"fmt"
	"maps"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The comment of the User Manager resources: set, changed and removed.
func TestAccUserManagerComment(t *testing.T) {
	menus := map[string]string{
		"routeros_user_manager_limitation.test":         "/user-manager/limitation",
		"routeros_user_manager_profile.test":            "/user-manager/profile",
		"routeros_user_manager_profile_limitation.test": "/user-manager/profile-limitation",
		"routeros_user_manager_router.test":             "/user-manager/router",
		"routeros_user_manager_user_group.test":         "/user-manager/user/group",
	}
	config := func(comment string) string {
		return fmt.Sprintf(`%[1]s
resource "routeros_user_manager_limitation" "test" {
  name = "t035"
  %[2]s
}
resource "routeros_user_manager_profile" "test" {
  name = "t035"
  %[2]s
}
resource "routeros_user_manager_profile_limitation" "test" {
  limitation = routeros_user_manager_limitation.test.name
  profile    = routeros_user_manager_profile.test.name
  %[2]s
}
resource "routeros_user_manager_router" "test" {
  name          = "t035"
  address       = "192.0.2.35"
  shared_secret = "t035"
  %[2]s
}
resource "routeros_user_manager_user_group" "test" {
  name = "t035"
  %[2]s
}
`, providerConfig, comment)
	}
	check := func(want string) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for address, path := range menus {
			checks = append(checks, testCheckRouterItemAttr(address, path, "comment", want))
		}
		return resource.ComposeTestCheckFunc(checks...)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/user-manager/profile", "routeros_user_manager_profile"),
				Steps: []resource.TestStep{
					{Config: config(`comment = "one"`), Check: check("one")},
					{Config: config(`comment = "two"`), Check: check("two")},
					{Config: config(""), Check: check("")},
				},
			})
		})
	}
}

// A comment that is removed from the configuration is cleared on the router.
func TestUserManagerCommentRemoved(t *testing.T) {
	for name, config := range map[string]map[string]string{
		"routeros_user_manager_limitation":         {"name": "t"},
		"routeros_user_manager_profile":            {"name": "t"},
		"routeros_user_manager_profile_limitation": {"limitation": "l", "profile": "p"},
		"routeros_user_manager_router":             {"name": "t", "address": "192.0.2.1"},
		"routeros_user_manager_user_group":         {"name": "t"},
	} {
		router, prior := MikrotikItem{".id": "*1"}, maps.Clone(config)
		for k, v := range config {
			router[SnakeToKebab(k)] = v
		}
		prior["id"], prior[KeyComment] = "*1", "old"
		sent, after := testApplySent(t, name, prior, config, &queueTypeTestClient{item: router})
		if v, ok := sent["comment"]; !ok || v != "" {
			t.Errorf("%s: sent %v, want an empty comment", name, sent)
		}
		if got := after[KeyComment]; !got.IsNull() && got.AsString() != "" {
			t.Errorf("%s: comment is %#v after the update", name, got)
		}
	}
}
