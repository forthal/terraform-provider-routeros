package routeros

import (
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testSystemCertificateSettings = "routeros_system_certificate_settings.test"

func TestAccSystemCertificateSettingsTest_basic(t *testing.T) {
	const path = "/certificate/settings"
	testRestoreItem(t, path, nil, "builtin-trust-store", "crl-download", "crl-store", "crl-use")
	// On a real router checking the revocation lists could refuse the certificate of the test's own connection.
	crlUse := strconv.FormatBool(os.Getenv("ROS_HARDWARE") == "")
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
						Config: testAccSystemCertificateSettingsConfig(`builtin_trust_store = ["fetch", "dns"]
crl_download = false
crl_store = "system"
crl_use = ` + crlUse),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testSystemCertificateSettings),
							testCheckRouterItemList(testSystemCertificateSettings, path, "builtin-trust-store",
								[]string{"dns", "fetch"}, false),
							testCheckRouterItemAttr(testSystemCertificateSettings, path, "crl-store", "system"),
							testCheckRouterItemAttr(testSystemCertificateSettings, path, "crl-use", crlUse),
						),
					},
					{
						ResourceName:      testSystemCertificateSettings,
						ImportState:       true,
						ImportStateId:     ".",
						ImportStateVerify: true,
					},
					{
						// Neither the order nor a value given twice is a change.
						Config:   testAccSystemCertificateSettingsConfig(`builtin_trust_store = ["dns", "fetch", "dns"]`),
						PlanOnly: true,
					},
					{
						// Left out: unchanged on the router.
						Config: testAccSystemCertificateSettingsConfig(`crl_download = true
crl_store = "ram"
crl_use = false`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemList(testSystemCertificateSettings, path, "builtin-trust-store",
								[]string{"dns", "fetch"}, false),
							testCheckRouterItemAttr(testSystemCertificateSettings, path, "crl-download", "true"),
							testCheckRouterItemAttr(testSystemCertificateSettings, path, "crl-store", "ram"),
							testCheckRouterItemAttr(testSystemCertificateSettings, path, "crl-use", "false"),
						),
					},
					{
						Config: testAccSystemCertificateSettingsConfig(`builtin_trust_store = ["untrusted"]
crl_download = false`),
						Check: testCheckRouterItemAttr(testSystemCertificateSettings, path, "builtin-trust-store", "untrusted"),
					},
					{
						Config: testAccSystemCertificateSettingsConfig(`builtin_trust_store = ["default"]`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testSystemCertificateSettings, path, "builtin-trust-store", "default"),
							resource.TestCheckTypeSetElemAttr(testSystemCertificateSettings, "current_defaults.*", "fetch"),
						),
					},
				},
			})
		})
	}
}

func testAccSystemCertificateSettingsConfig(attributes string) string {
	return providerConfig + `
resource "routeros_system_certificate_settings" "test" {
` + attributes + `
}
`
}
