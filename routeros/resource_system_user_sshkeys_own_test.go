package routeros

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testUserAddress2 = "routeros_system_user_sshkeys.test"

// The info of a key, with and without a comment in the key.
func TestAccUserSshKeyInfo(t *testing.T) {
	// t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/user/ssh-keys", "routeros_system_user_sshkeys"),
				Steps: []resource.TestStep{
					{
						Config: testUserSshKeyConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testUserAddress2),
							resource.TestCheckResourceAttr(testUserAddress2, "key_type", "rsa"),
						),
					},
					{
						// RouterOS 7.25 takes info; earlier releases only report it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testUserSshKeyConfig(), `comment     = "Test User"`, `comment     = "Test User"
  info        = "laptop"`, 1),
						Check: resource.TestCheckResourceAttr(testUserAddress2, "info", "laptop"),
					},
					{
						// RouterOS cannot change a key, so a new comment replaces it.
						Config: strings.Replace(testUserSshKeyConfig(), `comment     = "Test User"`, `comment     = "Test User 2"`, 1),
						Check:  resource.TestCheckResourceAttr(testUserAddress2, "comment", "Test User 2"),
					},
					{
						// A key with a comment: RouterOS reports the comment as info.
						Config: testUserSshKeyCommentConfig(""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testUserAddress2, "key_type", "ed25519"),
							resource.TestCheckResourceAttr(testUserAddress2, "info", "tester@example"),
						),
					},
					{
						// RouterOS takes info from the comment and ignores info, so a
						// different info would replace the key on every apply.
						Config:      testUserSshKeyCommentConfig(`info = "laptop"`),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(`info "laptop" differs from the comment of key`),
					},
					{
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config:   testUserSshKeyCommentConfig(`info = "tester@example"`),
						Check:    resource.TestCheckResourceAttr(testUserAddress2, "info", "tester@example"),
					},
				},
			})

		})
	}
}

func testUserSshKeyConfig() string {
	return providerConfig + `
resource "routeros_system_user" "test" {
  name     = "test-user-1"
  address  = ["0.0.0.0/0"]
  group    = "read"
  password = "secret"
  comment  = "Test User"
}

resource "routeros_system_user_sshkeys" "test" {
  depends_on  = [routeros_system_user.test]
  user        = "test-user-1"
  key         = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQCyJ1EvW98veNVzR3VamNgmu0xOd/JK9YNvP/pa4WC5eT90UbX4TN7dKEK/x2FCwnnG9u0FQhzG2qa/Cg8meUvlfydn6uxc0/WCeXTKSu6sT63noPO6m4fHY7gu3Zt+fOc/WYGch9sBeWjZlCS1mA2lajkWhM3J8TFWCFm2Zk4/S3s5mt6VLbwpQnH2LhE41+azzDEVhcR6i3FfdgOF/J+j2fYYHJsBEKoQA5zUac2zWmz7X4Rv/g11ZBRqdMpHSD58o5F9lBb13antu5GcEs5RXpXp08OyXuRV9qhFpDBC8DOMALSOgT3vnu8uJLgo8QIulERofj/cRXbLCsmvMbpioBuGFXWx3ha4Ntd6z07kUh2KVbaIQLd/629UHNvgIhoBLlREJ8E5vllsX+jh8hRITHcCiEwXcDO+gG3hvJt0+jm8S8SObE/IHk8VuwWdhIsSku5vd+wVlxm8VeJzjc0cjdIiytvsq8VpLudKEUiqR0f2tHcoq8H+xcJv3Ycu1i8="
  comment     = "Test User"
}
`
}

func testUserSshKeyCommentConfig(extra string) string {
	return providerConfig + `
resource "routeros_system_user" "test" {
  name     = "test-user-1"
  address  = ["0.0.0.0/0"]
  group    = "read"
  password = "secret"
  comment  = "Test User"
}

resource "routeros_system_user_sshkeys" "test" {
  depends_on = [routeros_system_user.test]
  user       = "test-user-1"
  key        = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFSFXHv7eSqu8G9TPobMwVsEsaBRT6x6XDzPHWBsw9Ht tester@example"
  ` + extra + `
}
`
}

func TestSshKeyComment(t *testing.T) {
	for key, want := range map[string]string{
		"ssh-ed25519 AAAAC3Nz":                          "",
		"ssh-ed25519 AAAAC3Nz tester@example":           "tester@example",
		"  ssh-ed25519\tAAAAC3Nz   two  spaces kept \n": "two  spaces kept",
		"ecdsa-sha2-nistp256 AAAAE2Vj host key":         "host key",
		"---- BEGIN SSH2 PUBLIC KEY ----":               "",
		"AAAAC3Nz tester@example":                       "",
		"":                                              "",
	} {
		if got := sshKeyComment(key); got != want {
			t.Errorf("sshKeyComment(%q) = %q, want %q", key, got, want)
		}
	}
}
