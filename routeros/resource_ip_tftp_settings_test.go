package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpTFTPSettings = "routeros_ip_tftp_settings.test"

func TestAccIpTFTPSettingsTest_basic(t *testing.T) {
	config := func(attrs string) string {
		return fmt.Sprintf(`%s
resource "routeros_ip_vrf" "test" {
  name       = "t035tftp"
  interfaces = ["none"]
}

resource "routeros_ip_tftp_settings" "test" {
  %s
  depends_on = [routeros_ip_vrf.test]
}
`, providerConfig, attrs)
	}
	before725 := func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil }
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
						Config: config("max_block_size = 1024"),
						Check:  resource.TestCheckResourceAttr(testIpTFTPSettings, "max_block_size", "1024"),
					},
					{
						SkipFunc: before725,
						Config:   config(`vrf = "t035tftp"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIpTFTPSettings, "vrf", "t035tftp"),
							resource.TestCheckResourceAttr(testIpTFTPSettings, "max_block_size", "1024"),
						),
					},
					// Left out, it stays (ADR-0003, rule 8).
					{
						SkipFunc: before725,
						Config:   config("max_block_size = 4096"),
						Check:    resource.TestCheckResourceAttr(testIpTFTPSettings, "vrf", "t035tftp"),
					},
					{
						SkipFunc: before725,
						Config:   config("max_block_size = 4096\n  vrf = \"main\""),
						Check:    resource.TestCheckResourceAttr(testIpTFTPSettings, "vrf", "main"),
					},
					{
						Config: config("max_block_size = 4096"),
						Check:  resource.TestCheckResourceAttr(testIpTFTPSettings, "max_block_size", "4096"),
					},
				},
			})
		})
	}
}

// A VRF that is left out stays, and is not sent.
func TestIpTFTPSettingsVrfLeftOut(t *testing.T) {
	staticTestSetVersion(t)
	RouterOSVersion = "7.25.3"
	client := &queueTypeTestClient{item: MikrotikItem{"max-block-size": "1024", "vrf": "vrf1"}}
	sent, after := testApplySent(t, "routeros_ip_tftp_settings",
		map[string]string{"id": "ip.tftp.settings", "max_block_size": "4096", "vrf": "vrf1"},
		map[string]string{"max_block_size": "1024"}, client)
	if v, ok := sent["vrf"]; ok || sent["max-block-size"] != "1024" {
		t.Errorf("sent %v (vrf %q)", sent, v)
	}
	if got := after["vrf"]; got.IsNull() || got.AsString() != "vrf1" {
		t.Errorf("vrf is %#v after the update", got)
	}
}
