package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testUserManagerUserAddress = "routeros_user_manager_user.test"

func TestAccUserManagerUserTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/user-manager/user", "routeros_user_manager_user"),
				Steps: []resource.TestStep{
					{
						Config: testAccUserManagerUserConfig(""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testUserManagerUserAddress),
							resource.TestCheckResourceAttr(testUserManagerUserAddress, "name", "test-user"),
							resource.TestCheckResourceAttr(testUserManagerUserAddress, "shared_users", "1"),
						),
					},
					// A number without quotes, as configurations wrote it when the attribute was a number.
					{
						Config: testAccUserManagerUserConfig(`shared_users = 5`),
						Check:  resource.TestCheckResourceAttr(testUserManagerUserAddress, "shared_users", "5"),
					},
					{
						Config: testAccUserManagerUserConfig(`shared_users = "unlimited"`),
						Check:  resource.TestCheckResourceAttr(testUserManagerUserAddress, "shared_users", "unlimited"),
					},
					// RouterOS writes 0 as unlimited: no change.
					{
						Config:   testAccUserManagerUserConfig(`shared_users = 0`),
						PlanOnly: true,
					},
					{
						Config: testAccUserManagerUserConfig(`shared_users = 3`),
						Check:  resource.TestCheckResourceAttr(testUserManagerUserAddress, "shared_users", "3"),
					},
					// The state holds 0 or unlimited, as the update read it.
					{
						Config: testAccUserManagerUserConfig(`shared_users = 0`),
						Check:  testCheckNumberOrWordZero(testUserManagerUserAddress, "shared_users", "unlimited"),
					},
					{
						Config: testAccUserManagerUserConfig(""),
						Check:  resource.TestCheckResourceAttr(testUserManagerUserAddress, "shared_users", "1"),
					},
					// A number RouterOS stores as another value only gets a warning, as the
					// attribute was a number: the apply works and the plan shows a change, as before.
					{
						Config:             testAccUserManagerUserConfig(`shared_users = 2147483648`),
						ExpectNonEmptyPlan: true,
					},
				},
			})
		})
	}
}

// The plan does not show the secret of the one-time codes, and it reaches the
// router.
func TestAccUserManagerUserTest_otpSecret(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/user-manager/user", "routeros_user_manager_user"),
				Steps: []resource.TestStep{
					{
						Config: testAccUserManagerUserConfig(`otp_secret = "JBSWY3DPEHPK3PXP"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testUserManagerUserAddress, "/user-manager/user", "otp-secret", "JBSWY3DPEHPK3PXP"),
							resource.TestCheckResourceAttr(testUserManagerUserAddress, "otp_secret", "JBSWY3DPEHPK3PXP"),
						),
					},
				},
			})
		})
	}
}

func TestUserManagerUserOtpSecretSensitive(t *testing.T) {
	if !ResourceUserManagerUser().Schema["otp_secret"].Sensitive {
		t.Error("the plan shows otp_secret")
	}
}

// A state written by the last release, where shared_users was a number, is
// upgraded without a change.
func TestAccUserManagerUserTest_stateUpgrade(t *testing.T) {
	testAccStateUpgradeFromRelease(t, "/user-manager/user", testUserManagerUserAddress,
		testAccUserManagerUserConfig(`shared_users = 5`),
		testAccUserManagerUserConfig(`shared_users = 5`), "shared_users", "5",
		testAccUserManagerUserConfig(`shared_users = "unlimited"`), "unlimited")
}

func testAccUserManagerUserConfig(attrs string) string {
	return providerConfig + `

resource "routeros_user_manager_user" "test" {
  name     = "test-user"
  password = "password"
  ` + attrs + `
}
`
}
