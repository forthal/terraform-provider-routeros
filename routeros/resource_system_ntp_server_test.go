package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testSystemNtpServer = "routeros_system_ntp_server.test"

func TestAccSystemNtpServerTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccSystemNtpServerConfig("true", "10"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testSystemNtpServer),
							resource.TestCheckResourceAttr(testSystemNtpServer, "enabled", "true"),
							resource.TestCheckResourceAttr(testSystemNtpServer, "local_clock_stratum", "10"),
						),
					},
					{
						Config: testAccSystemNtpServerConfig("false", "3"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testSystemNtpServer, "enabled", "false"),
							resource.TestCheckResourceAttr(testSystemNtpServer, "local_clock_stratum", "3"),
						),
					},
				},
			})

		})
	}
}

func testAccSystemNtpServerConfig(param, stratum string) string {
	return fmt.Sprintf(`%v

resource "routeros_system_ntp_server" "test" {
	enabled             = %v
	broadcast           = %v
	multicast           = %v
	manycast            = %v
	use_local_clock     = %v
	local_clock_stratum = %v
}
`, providerConfig, param, param, param, param, param, stratum)
}

// The key and the server that names it in one apply: RouterOS does not know the number of a new key at once.
func TestAccSystemNtpServerAuthKey(t *testing.T) {
	config := func(key string) string {
		return providerConfig + `
resource "routeros_system_ntp_key" "test" {
	key_id  = 103
	key_val = "lifecycle"
}
resource "routeros_system_ntp_server" "test" {
	enabled  = false
	auth_key = ` + key + `
	# With "none", too: the server lets go of the key before the key goes away.
	depends_on = [routeros_system_ntp_key.test]
}
`
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/system/ntp/key", "routeros_system_ntp_key"),
				Steps: []resource.TestStep{
					{
						Config: config("routeros_system_ntp_key.test.key_id"),
						Check:  resource.TestCheckResourceAttr(testSystemNtpServer, "auth_key", "103"),
					},
					{
						Config: config(`"none"`),
						Check:  resource.TestCheckResourceAttr(testSystemNtpServer, "auth_key", "none"),
					},
				},
			})
		})
	}
}
