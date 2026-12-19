package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpSSHServerSettings = "routeros_ip_ssh_server.test"

func TestAccIpSSHServerSettingsTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			crypto := func(b bool) (string, string, string) {
				attr, value := testAccIpSSHServerSettingsCrypto(t, b)
				return testIpSSHServerSettings, attr, value
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccIpSSHServerSettingsConfig(t, true, "both", 1024),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpSSHServerSettings),
							resource.TestCheckResourceAttr(crypto(true)),
							resource.TestCheckResourceAttr(testIpSSHServerSettings, "always_allow_password_login", "true"),
							resource.TestCheckResourceAttr(testIpSSHServerSettings, "forwarding_enabled", "both"),
							resource.TestCheckResourceAttr(testIpSSHServerSettings, "host_key_size", "1024"),
						),
					},
					{
						Config: testAccIpSSHServerSettingsConfig(t, false, "no", 2048),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(crypto(false)),
							resource.TestCheckResourceAttr(testIpSSHServerSettings, "always_allow_password_login", "false"),
							resource.TestCheckResourceAttr(testIpSSHServerSettings, "forwarding_enabled", "no"),
							resource.TestCheckResourceAttr(testIpSSHServerSettings, "host_key_size", "2048"),
						),
					},
				},
			})
		})
	}
}

// testAccIpSSHServerSettingsCrypto picks the crypto attribute the router
// supports: allow_none_crypto is gone in newer RouterOS, where strong_crypto
// satisfies the ExactlyOneOf instead.
func testAccIpSSHServerSettingsCrypto(t *testing.T, b bool) (attr, value string) {
	if testCheckMinVersion(t, rosSshAllowNoneCryptoRemoved) {
		return "strong_crypto", fmt.Sprint(!b)
	}
	return "allow_none_crypto", fmt.Sprint(b)
}

func testAccIpSSHServerSettingsConfig(t *testing.T, b bool, fwd string, kSize int) string {
	attr, value := testAccIpSSHServerSettingsCrypto(t, b)
	return fmt.Sprintf(`%v

resource "routeros_ip_ssh_server" "test" {
	%v = %v
	always_allow_password_login = %v
	forwarding_enabled          = "%v"
	host_key_size               = %v
}
`, providerConfig, attr, value, b, fwd, kSize)
}
