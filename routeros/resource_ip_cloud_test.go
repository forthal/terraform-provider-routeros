package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpCloudAddress = "routeros_ip_cloud.test"

func TestAccIpCloudTest_basic(t *testing.T) {
	testRestoreItem(t, "/ip/cloud", nil, "ddns-enabled", "ddns-update-interval", "update-time")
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
						Config: testAccIpCloudConfig(0),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpCloudAddress),
							resource.TestCheckResourceAttr(testIpCloudAddress, "ddns_update_interval", "none"),
						),
					},
					{
						Config: testAccIpCloudConfig(1),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpCloudAddress),
							resource.TestCheckResourceAttr(testIpCloudAddress, "ddns_update_interval", "15m"),
							resource.TestCheckResourceAttr(testIpCloudAddress, "update_time", "false"),
						),
					},
					{
						Config: testAccIpCloudConfig(0),
						// Left out while another attribute changes: the router keeps it.
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIpCloudAddress, "ddns_update_interval", "none"),
							resource.TestCheckResourceAttr(testIpCloudAddress, "update_time", "false"),
						),
					},
					{
						Config: testAccIpCloudConfig(2),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpCloudAddress),
							resource.TestCheckResourceAttr(testIpCloudAddress, "ddns_update_interval", "10m"),
							resource.TestCheckResourceAttr(testIpCloudAddress, "update_time", "true"),
						),
					},
					{
						Config: testAccIpCloudConfig(3),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpCloudAddress),
							resource.TestCheckResourceAttr(testIpCloudAddress, "ddns_update_interval", "none"),
							// Left out: the router keeps it.
							resource.TestCheckResourceAttr(testIpCloudAddress, "update_time", "true"),
						),
					},
					{
						Config: testAccIpCloudConfig(1),
						Check:  resource.TestCheckResourceAttr(testIpCloudAddress, "update_time", "false"),
					},
				},
			})
		})
	}
}

func testAccIpCloudConfig(n int) string {
	var conf = []string{
		`
resource "routeros_ip_cloud" "test" {
  ddns_enabled         = true
  ddns_update_interval = "none"
}`,
		`
resource "routeros_ip_cloud" "test" {
  ddns_enabled         = true
  ddns_update_interval = "15m"
  update_time          = false
}`,
		`
resource "routeros_ip_cloud" "test" {
  ddns_enabled         = true
  ddns_update_interval = "600"
  update_time          = true
}`,
		`
resource "routeros_ip_cloud" "test" {
  ddns_enabled = true
}`,
	}
	return providerConfig + conf[n]
}

// Back to Home is in /ip/cloud on arm64 CHR only. It stays revoked and
// disabled; only the preferred relay changes.
func TestAccIpCloudTest_arm64(t *testing.T) {
	testRequireArch(t, "arm64")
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
						Config: testAccIpCloudBackToHomeConfig("eu"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpCloudAddress),
							resource.TestCheckResourceAttr(testIpCloudAddress, "back_to_home_vpn", "revoked-and-disabled"),
							resource.TestCheckResourceAttr(testIpCloudAddress, "vpn_prefer_relay_code", "eu"),
						),
					},
					{
						Config: testAccIpCloudBackToHomeConfig(""),
						Check:  resource.TestCheckResourceAttr(testIpCloudAddress, "vpn_prefer_relay_code", ""),
					},
				},
			})
		})
	}
}

func testAccIpCloudBackToHomeConfig(relay string) string {
	return providerConfig + fmt.Sprintf(`
resource "routeros_ip_cloud" "test" {
  ddns_update_interval  = "none"
  back_to_home_vpn      = "revoked-and-disabled"
  vpn_prefer_relay_code = %q
}`, relay)
}
