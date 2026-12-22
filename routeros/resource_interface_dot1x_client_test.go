package routeros

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/interface/dot1x/client", "routeros_interface_dot1x_client"),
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

// A value read from the router is not sent back when check_certificate is not
// configured: a router downgraded to a release before 7.26 would refuse it.
func TestInterfaceDot1xClient_checkCertificateSent(t *testing.T) {
	setTestRouterOSVersion(t, "7.26")
	res := ResourceInterfaceDot1xClient()
	for _, tt := range []struct {
		name   string
		config map[string]cty.Value
		sent   bool
	}{
		{"left out", nil, false},
		{"configured", map[string]cty.Value{"check_certificate": cty.StringVal("yes")}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			item, _ := TerraformResourceDataToMikrotik(res.Schema, res.Data(&terraform.InstanceState{
				ID:         "*1",
				Attributes: map[string]string{"id": "*1", "check_certificate": "yes"},
				RawConfig:  rawConfigFor(res, tt.config),
			}))
			if v, sent := item["check-certificate"]; sent != tt.sent {
				t.Errorf("check-certificate = %q, sent %v, want sent %v", v, sent, tt.sent)
			}
		})
	}
}

func TestInterfaceDot1xClient_checkCertificateVersion(t *testing.T) {
	res := ResourceInterfaceDot1xClient()
	yes := map[string]cty.Value{"check_certificate": cty.StringVal("yes")}
	for _, tt := range []struct {
		version string
		config  map[string]cty.Value
		fails   bool
	}{
		{"7.24.8", yes, true},
		{"7.25.3", yes, true},
		{"7.25.3", nil, false},
		{"7.26rc2", yes, false},
		{"7.26", yes, false},
		{"", yes, false},
	} {
		setTestRouterOSVersion(t, tt.version)
		_, err := res.Diff(context.Background(), &terraform.InstanceState{
			ID:         "*1",
			Attributes: map[string]string{"id": "*1"},
			RawConfig:  rawConfigFor(res, tt.config),
		}, terraform.NewResourceConfigRaw(nil), nil)
		if fails := err != nil && strings.Contains(err.Error(), "needs RouterOS 7.26"); fails != tt.fails || (err != nil && !fails) {
			t.Errorf("version %q, configured %v: got error %v, want an error: %v", tt.version, tt.config != nil, err, tt.fails)
		}
	}
}
