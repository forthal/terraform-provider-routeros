package routeros

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccUserManagerSettingsTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerSettings, lifecycleOwn{
		config: lifecycleCertificates,
		values: map[string]ownValue{"certificate": lifecycleCertificate, "radsec_certificate": lifecycleCertificate},
	})
}

func TestAccUserManagerAdvancedTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerAdvanced, lifecycleOwn{
		cleared: why{planShowsIt: {"paypal_password", "paypal_signature", "paypal_user", "web_private_password",
			"web_private_username"}},
		preset: why{staysOnPlan: {"paypal_password", "paypal_signature", "paypal_user", "web_private_password",
			"web_private_username"}},
	})
}

func TestAccUserManagerAttributeTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerAttribute)
}

func TestAccUserManagerDatabaseTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerDatabase, lifecycleOwn{
		before: []ownFunc{{
			why: "the database leaves its files in every directory it was in",
			run: func(t *testing.T) { testRemoveFiles(t, "lifecycle-um-") },
		}},
	})
}

func TestAccUserManagerUserProfileTest_basic(t *testing.T) {
	user := func(name string) ref { return ref{"routeros_user_manager_user." + name + ".name", "lifecycle-" + name} }
	profile := func(name string) ref {
		return ref{"routeros_user_manager_profile." + name + ".name", "lifecycle-" + name}
	}
	testLifecycle(t, lifecycleUserManagerUserProfile, lifecycleOwn{
		config: ownConfig{why: "it connects a user with a profile", hcl: `
resource "routeros_user_manager_user" "a" {
  name = "lifecycle-a"
}
resource "routeros_user_manager_user" "b" {
  name = "lifecycle-b"
}
resource "routeros_user_manager_profile" "a" {
  name = "lifecycle-a"
}
resource "routeros_user_manager_profile" "b" {
  name = "lifecycle-b"
}
`},
		values: map[string]ownValue{
			"user":    {pair{user("a"), user("b")}, "a user that exists"},
			"profile": {pair{profile("a"), profile("b")}, "a profile that exists"},
		},
		replaced: why{"RouterOS has no set in this menu": {"profile", "user"}},
		beforeImport: []ownStep{
			{why: "another user alone replaces it, too", values: map[string]any{"user": user("a")}, replaced: true},
			{why: "and another profile alone", values: map[string]any{"user": user("a"), "profile": profile("a")}, replaced: true},
		},
	})
}

// testRemoveFiles removes the files and directories whose names start with
// prefix when the test ends, the content of a directory first.
func testRemoveFiles(t *testing.T, prefix string) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		return // No router.
	}
	t.Cleanup(func() {
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Errorf("removing the files %s*: %v", prefix, err)
			return
		}
		defer closeClient()
		files, err := ReadItems(nil, "/file", c)
		if err != nil {
			t.Errorf("removing the files %s*: %v", prefix, err)
			return
		}
		slices.SortFunc(*files, func(a, b MikrotikItem) int { return len(b["name"]) - len(a["name"]) })
		for _, f := range *files {
			if !strings.HasPrefix(f["name"], prefix) {
				continue
			}
			if err := DeleteItem(&ItemId{Id, f[".id"]}, "/file", c); err != nil {
				t.Errorf("removing the file %s: %v", f["name"], err)
			}
		}
	})
}
