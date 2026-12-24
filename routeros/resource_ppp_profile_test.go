package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testPPPProfile = "routeros_ppp_profile.test"

func TestAccPPPProfileTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/ppp/profile", "routeros_ppp_profile"),
				Steps: []resource.TestStep{
					{
						Config: testAccPPPProfileConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testPPPProfile),
							resource.TestCheckResourceAttr(testPPPProfile, "name", "profile1"),
						),
					},
					{
						// RouterOS stores both as "required".
						Config: testAccPPPProfileEncryptionConfig("required"),
						Check:  testCheckPPPProfileRequired(),
					},
					{
						// The word of the upstream provider stays accepted, without a diff.
						Config: testAccPPPProfileEncryptionConfig("require"),
						Check:  testCheckPPPProfileRequired(),
					},
					{
						Config:   testAccPPPProfileEncryptionConfig("require"),
						PlanOnly: true,
					},
				},
			})

		})
	}
}

// require, the word of the upstream provider, shows a warning and no change.
func TestPPPProfileRequire(t *testing.T) {
	r := Provider().ResourcesMap["routeros_ppp_profile"]
	for _, attr := range []string{"use_encryption", "use_ipv6", "use_mpls"} {
		for word, want := range map[string]string{"require": "warning", "required": "", "default": "", "req": "error"} {
			got := ""
			for _, d := range r.Validate(terraform.NewResourceConfigRaw(map[string]any{"name": "n", attr: word})) {
				if got = "error"; d.Severity == diag.Warning && strings.Contains(d.Summary, `write "required"`) {
					got = "warning"
				}
			}
			if got != want {
				t.Errorf("%s = %q: %q, want %q", attr, word, got, want)
			}
		}
		suppress := r.Schema[attr].DiffSuppressFunc
		if !suppress(attr, "required", "require", nil) || suppress(attr, "yes", "require", nil) || suppress(attr, "required", "no", nil) {
			t.Errorf("%s: only require for required is no change", attr)
		}
	}
}

func testAccPPPProfileConfig() string {
	return providerConfig + `
	resource "routeros_ppp_profile" "test" {
		name        = "profile1"
		rate_limit  = "10M/200k"
		use_upnp    = "no"
		dns_server  = ["8.8.8.8", "1.1.1.1"]
	}
`
}

func testAccPPPProfileEncryptionConfig(useEncryption string) string {
	return providerConfig + `
	resource "routeros_ppp_profile" "test" {
		name           = "profile1"
		rate_limit     = "10M/200k"
		use_upnp       = "no"
		dns_server     = ["8.8.8.8", "1.1.1.1"]
		use_encryption = "` + useEncryption + `"
		use_ipv6       = "` + useEncryption + `"
		use_mpls       = "` + useEncryption + `"
	}
`
}

func testCheckPPPProfileRequired() resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(testPPPProfile, "use_encryption", "required"),
		resource.TestCheckResourceAttr(testPPPProfile, "use_ipv6", "required"),
		resource.TestCheckResourceAttr(testPPPProfile, "use_mpls", "required"),
	)
}
