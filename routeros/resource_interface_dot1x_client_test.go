package routeros

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceDot1xClient = "routeros_interface_dot1x_client.test"

func TestAccInterfaceDot1xClientTest_checkCertificate(t *testing.T) {
	before726 := func() (bool, error) { return !testCheckMinVersion(t, "7.26"), nil }
	from726 := func() (bool, error) { return testCheckMinVersion(t, "7.26"), nil }

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/dot1x/client", "routeros_interface_dot1x_client"),
				Steps: []resource.TestStep{
					{
						// Left out: works on every release.
						Config: testAccInterfaceDot1xClientConfig("one", ""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceDot1xClient),
							resource.TestCheckResourceAttr(testInterfaceDot1xClient, "comment", "one"),
						),
					},
					{
						// RouterOS 7.26 sets yes on a new client.
						SkipFunc: before726,
						Config:   testAccInterfaceDot1xClientConfig("one", ""),
						Check:    resource.TestCheckResourceAttr(testInterfaceDot1xClient, "check_certificate", "yes"),
					},
					{
						// RouterOS before 7.26 does not have check-certificate.
						SkipFunc:    from726,
						Config:      testAccInterfaceDot1xClientConfig("one", "yes"),
						ExpectError: regexp.MustCompile(`check_certificate needs RouterOS 7\.26`),
					},
					{
						SkipFunc: before726,
						Config:   testAccInterfaceDot1xClientConfig("one", "yes-without-crl"),
						Check:    resource.TestCheckResourceAttr(testInterfaceDot1xClient, "check_certificate", "yes-without-crl"),
					},
					{
						SkipFunc: before726,
						Config:   testAccInterfaceDot1xClientConfig("one", "no"),
						Check:    resource.TestCheckResourceAttr(testInterfaceDot1xClient, "check_certificate", "no"),
					},
					{
						// Removed from the configuration: another change keeps the value on the router.
						SkipFunc: before726,
						Config:   testAccInterfaceDot1xClientConfig("two", ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceDot1xClient, "comment", "two"),
							resource.TestCheckResourceAttr(testInterfaceDot1xClient, "check_certificate", "no"),
						),
					},
				},
			})
		})
	}
}

func testAccInterfaceDot1xClientConfig(comment, checkCertificate string) string {
	if checkCertificate != "" {
		checkCertificate = `check_certificate = "` + checkCertificate + `"`
	}
	return providerConfig + `
resource "routeros_interface_dot1x_client" "test" {
	interface   = "ether3"
	identity    = "test"
	eap_methods = ["eap-peap", "eap-mschapv2"]
	disabled    = true
	comment     = "` + comment + `"
	` + checkCertificate + `
}
`
}
