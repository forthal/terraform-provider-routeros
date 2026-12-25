package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpHotspotUserProfile = "routeros_ip_hotspot_user_profile.test"

func TestAccIpHotspotUserProfileTest_basic(t *testing.T) {
	// t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/hotspot/user/profile", "routeros_ip_hotspot_user_profile"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpHotspotUserProfileConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpHotspotUserProfile),
							resource.TestCheckResourceAttr(testIpHotspotUserProfile, "advertise", "true"),
							// In the order given, the duplicate kept: the
							// last interval repeats (a list, not a set).
							resource.TestCheckResourceAttr(testIpHotspotUserProfile, "advertise_interval.#", "3"),
							resource.TestCheckResourceAttr(testIpHotspotUserProfile, "advertise_interval.0", "20s"),
							resource.TestCheckResourceAttr(testIpHotspotUserProfile, "advertise_interval.1", "10s"),
							resource.TestCheckResourceAttr(testIpHotspotUserProfile, "advertise_interval.2", "10s"),
						),
					},
				},
			})

		})
	}
}

// Without the cookie: the timeout, which the router has and the configuration
// does not, would turn it on again.
func TestAccIpHotspotUserProfileMacCookie(t *testing.T) {
	config := func(attributes string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_hotspot_user_profile" "test" {
  name = "t035-cookie"
  %s
}
`, attributes)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/hotspot/user/profile", "routeros_ip_hotspot_user_profile"),
				Steps: []resource.TestStep{
					{Config: config("add_mac_cookie = true\n  mac_cookie_timeout = \"5d\"")},
					{Config: config(`add_mac_cookie = true`)},
					{
						Config: config(`add_mac_cookie = false`),
						Check:  testCheckRouterItemValues(testIpHotspotUserProfile, "/ip/hotspot/user/profile", "add-mac-cookie", "false"),
					},
				},
			})
		})
	}
}

func testAccIpHotspotUserProfileConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_ip_hotspot_user_profile" "test" {
  add_mac_cookie     = true
  address_list       = ["list-1"]
  idle_timeout       = "none"
  keepalive_timeout  = "2m"
  mac_cookie_timeout = "3d"
  name               = "new-profile"
  shared_users       = 3
  status_autorefresh = "2m"
  transparent_proxy  = true
  advertise          = true
  advertise_interval = ["20s", "10s", "10s"]
}
`, providerConfig)
}
