package routeros

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testRemoveSmbDirectories removes what the shares of the common test leave behind.
func testRemoveSmbDirectories(t *testing.T) {
	testRemoveRouterFiles(t, "lifecycle", "lifecycle-a", "lifecycle-b", "lifecycle-changed")
}

func TestSmbDirectoryEqual(t *testing.T) {
	for _, tt := range []struct {
		old, new string
		want     bool
	}{
		{"/backup", "backup", true},
		{"backup", "/backup", true},
		{"/disk1/backup", "disk1/backup", true},
		{"/backup", "/backup", true},
		{"", "", true},
		{"/backup", "other", false},
		{"/backup", "", false}, // the attribute was removed
		{"/", "", false},       // all files, and the directory called as the share
		{"", "/", false},
		{"/backup", "backup/", false}, // not measured
	} {
		if got := smbDirectoryEqual("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("%q and %q: %v, want %v", tt.old, tt.new, got, tt.want)
		}
	}
}

// A share for one user, as in the example. Nothing says disabled, which has to be false
// then; the server itself is off. The user of the share changes in one apply with the list,
// and the destroy takes the share and its user together.
func TestAccIpSmbSharesOfUser(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	const (
		share     = "routeros_ip_smb_shares.test"
		directory = "t068-share"
	)
	config := func(user, directory string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_smb" "test" {
  enabled = "no"
}

resource "routeros_ip_smb_users" "%[1]s" {
  name     = "t068-%[1]s"
  password = "t068-Test-1"
}

resource "routeros_ip_smb_shares" "test" {
  name               = "t068-share"
  directory          = "%[2]s"
  valid_users        = [routeros_ip_smb_users.%[1]s.name]
  require_encryption = true
  depends_on         = [routeros_ip_smb.test]
}
`, user, directory)
	}
	// onRouter checks what the router has for the one user of the share.
	onRouter := func(user string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			item, err := testReadItem("/ip/smb/shares", []string{"name=t068-share"})
			if err != nil {
				return err
			}
			if item["valid-users"] != user {
				return fmt.Errorf("valid-users of the share is %q, want %q; empty is a share for everybody", item["valid-users"], user)
			}
			return nil
		}
	}
	hasDirectory := func() (bool, error) {
		files, err := testReadAll("/file")
		return slices.ContainsFunc(files, func(f MikrotikItem) bool { return strings.TrimPrefix(f["name"], "/") == directory }), err
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			testRemoveRouterFiles(t, directory)
			testRestoreItem(t, "/ip/smb", nil, "enabled")
			made := false
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testCheckResourceDestroy("/ip/smb/shares", "routeros_ip_smb_shares"),
					testCheckResourceDestroy("/ip/smb/users", "routeros_ip_smb_users"),
					func(*terraform.State) error { // the description of directory says so
						if now, err := hasDirectory(); err != nil || made && !now {
							return fmt.Errorf("the directory went with the share (%v)", err)
						}
						return nil
					},
				),
				Steps: []resource.TestStep{
					{
						Config: config("a", directory),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(share, "disabled", "false"),
							resource.TestCheckResourceAttr("routeros_ip_smb_users.a", "disabled", "false"),
							resource.TestCheckResourceAttr(share, "require_encryption", "true"),
							onRouter("t068-a"),
							func(*terraform.State) (err error) {
								made, err = hasDirectory()
								return err
							},
						),
					},
					{
						Config: config("a", "/"+directory),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						Config: config("b", directory),
						Check:  onRouter("t068-b"),
					},
				},
			})
			testAnswer(t, "the share makes its directory while the server is off: %v", made)
		})
	}
}

// What a share shows after its only user is removed on the router. An empty list would be a
// share for everybody, as the description of valid_users warns.
func TestAccIpSmbSharesUserInUse(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testWithClients(t, func(t *testing.T, c Client) {
		testRemoveRouterFiles(t, "t068-used")
		user, err := CreateItem(t.Context(), MikrotikItem{"name": "t068-used", "password": "t068-Test-1"}, "/ip/smb/users", c)
		if err != nil {
			t.Fatal(err)
		}
		id, gone := &ItemId{Id, user.GetID(Id)}, false
		t.Cleanup(func() {
			if gone {
				return
			}
			if err := DeleteItem(id, "/ip/smb/users", c); err != nil {
				t.Errorf("removing the user: %v", err)
			}
		})
		// After the clean-up of the user, so it runs before that one.
		testAddItem(t, c, "/ip/smb/shares", MikrotikItem{"name": "t068-used", "valid-users": "t068-used", "disabled": "yes"})
		err = DeleteItem(id, "/ip/smb/users", c)
		gone = err == nil
		item, readErr := testReadItem("/ip/smb/shares", []string{"name=t068-used"})
		if readErr != nil {
			t.Fatal(readErr)
		}
		t.Run("not for everybody", func(t *testing.T) {
			if item["valid-users"] == "" {
				t.Errorf("the share is for everybody after its only user is gone")
			}
		})
		testAnswer(t, "the only user of a share is removed: error %v, then valid-users=%q", err, item["valid-users"])
	})
}

// The shares and the users that the router has by itself come into the configuration by an
// import, as the descriptions say, and can be disabled. They stay on the router.
func TestAccIpSmbBuiltIn(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	for _, transport := range testNames {
		for _, menu := range []struct{ path, resource string }{
			{"/ip/smb/shares", "routeros_ip_smb_shares"},
			{"/ip/smb/users", "routeros_ip_smb_users"},
		} {
			t.Run(transport+menu.path, func(t *testing.T) {
				testSetTransportEnv(t, transport)
				items, err := testReadAll(menu.path)
				if err != nil {
					t.Fatal(err)
				}
				i := slices.IndexFunc(items, func(item MikrotikItem) bool { return BoolFromMikrotikJSON(item["default"]) })
				for _, item := range items {
					testAnswer(t, "%s has %s: default=%s dynamic=%s disabled=%s", menu.path, item["name"], item["default"], item["dynamic"], item["disabled"])
				}
				if i < 0 {
					t.Skipf("the router has no item of its own in %s", menu.path)
				}
				find := []string{"name=" + items[i]["name"]}
				// The configuration below has only the name, so the apply clears the rest.
				testRestoreItem(t, menu.path, find, "directory", "valid-users", "invalid-users", "read-only", "require-encryption",
					"comment", "disabled")
				config := func(disabled bool) string {
					return providerConfig + fmt.Sprintf(`
resource "%s" "test" {
  name     = %q
  disabled = %t
}
`, menu.resource, items[i]["name"], disabled)
				}
				resource.Test(t, resource.TestCase{
					PreCheck:                 func() { testAccPreCheck(t) },
					ProtoV5ProviderFactories: testAccProviderFactories,
					Steps: []resource.TestStep{
						{
							Config:             config(true),
							ResourceName:       menu.resource + ".test",
							ImportState:        true,
							ImportStateId:      items[i]["name"],
							ImportStatePersist: true,
						},
						{
							Config: config(true),
							Check: resource.ComposeTestCheckFunc(
								resource.TestCheckResourceAttr(menu.resource+".test", "default", "true"),
								resource.TestCheckResourceAttr(menu.resource+".test", "disabled", "true"),
							),
						},
						{ // out of the state, and still on the router
							Config: providerConfig + fmt.Sprintf(`
removed {
  from = %s.test

  lifecycle {
    destroy = false
  }
}
`, menu.resource),
							Check: func(*terraform.State) error {
								item, err := testReadItem(menu.path, find)
								if err == nil && !BoolFromMikrotikJSON(item["disabled"]) {
									err = fmt.Errorf("%v is not disabled", find)
								}
								return err
							},
						},
					},
				})
			})
		}
	}
}

// What a destroy does with the share and the user that the router has by itself, for the log of the job
// (testAnswer): DeleteItem sends the same. RouterOS 7.24.8, 7.25.3 and 7.26rc4 remove both without an error, and
// one that is added again has default=false. TestAccIpSmbBuiltIn needs those of the router: so this runs after it,
// and only on a virtual router.
func TestAccIpSmbDefaultItems(t *testing.T) {
	testRequireCHR(t, "it removes the share and the user that the router has by itself")
	testWithClients(t, func(t *testing.T, c Client) {
		for _, tt := range []struct {
			path, name string
			keys       []string // to add it again
		}{
			{"/ip/smb/shares", "pub", []string{"name", "comment", "directory", "disabled", "invalid-users", "read-only", "require-encryption", "valid-users"}},
			{"/ip/smb/users", "guest", []string{"name", "comment", "disabled", "read-only"}},
		} {
			find := func() MikrotikItem {
				t.Helper()
				items, err := testReadAll(tt.path)
				if err != nil {
					t.Fatal(err)
				}
				for _, item := range items {
					if item[KeyName] == tt.name {
						return item
					}
				}
				return nil
			}
			before := find()
			if before == nil {
				testAnswer(t, "%s has no %s", tt.path, tt.name)
				continue
			}
			err := DeleteItem(&ItemId{Id, before.GetID(Id)}, tt.path, c)
			after := find()
			testAnswer(t, "%s remove %s (default=%q disabled=%q): error %v, then it is there: %v", tt.path, tt.name,
				before["default"], before["disabled"], err, after != nil)
			if after != nil {
				continue
			}
			item := MikrotikItem{}
			for _, key := range tt.keys {
				if v := before[key]; v != "" {
					item[key] = v
				}
			}
			if _, err := CreateItem(t.Context(), item, tt.path, c); err != nil {
				t.Errorf("adding %s to %s again: %v", tt.name, tt.path, err)
			}
			testAnswer(t, "%s %s added again: default=%q", tt.path, tt.name, find()["default"])
		}
	})
}
