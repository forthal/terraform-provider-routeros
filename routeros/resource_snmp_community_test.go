package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testSNMPCommunityAddress = "routeros_snmp_community.test"

func TestAccSNMPCommunityTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/snmp/community", "routeros_snmp_community"),
				Steps: []resource.TestStep{
					{
						Config: testAccSNMPCommunityConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testSNMPCommunityAddress),
							resource.TestCheckResourceAttr(testSNMPCommunityAddress, "name", "private"),
						),
					},
					{
						// The example of the page and of the error for an empty list: the plan after it is empty.
						Config: strings.Replace(testAccSNMPCommunityConfig(), "comment ", "addresses = [\"192.0.2.10\", \"2001:db8::/64\"]\n\tcomment ", 1),
						Check:  resource.TestCheckResourceAttr(testSNMPCommunityAddress, "addresses.#", "2"),
					},
					{
						// SHA-2 authentication, RouterOS 7.25 and newer.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config:   strings.Replace(testAccSNMPCommunityConfig(), `"MD5"`, `"SHA256"`, 1),
						Check:    resource.TestCheckResourceAttr(testSNMPCommunityAddress, "authentication_protocol", "SHA256"),
					},
					{
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config:   strings.Replace(testAccSNMPCommunityConfig(), `"MD5"`, `"SHA512"`, 1),
						Check:    resource.TestCheckResourceAttr(testSNMPCommunityAddress, "authentication_protocol", "SHA512"),
					},
				},
			})
		})
	}
}

func testAccSNMPCommunityConfig() string {
	return providerConfig + `
resource "routeros_snmp_community" "test" {
	authentication_password = "authpasswd"
	authentication_protocol = "MD5"
	comment                 = "Comment"
	disabled                = true
	encryption_password     = "encpassword"
	encryption_protocol     = "DES"
	name                    = "private"
	read_access             = true
	security                = "private"
	write_access            = true
}`
}
