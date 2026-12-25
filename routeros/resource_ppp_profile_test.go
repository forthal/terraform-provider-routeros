package routeros

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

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
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ppp/profile", "routeros_ppp_profile"),
				Steps: []resource.TestStep{
					{
						Config: testAccPPPProfileConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testPPPProfile),
							resource.TestCheckResourceAttr(testPPPProfile, "name", "profile1"),
						),
					},
					{
						// RouterOS completes the word of the upstream provider, and the provider refuses it.
						Config:      testAccPPPProfileEncryptionConfig("require"),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(`(?s)use_encryption.*"required"`),
					},
					{
						Config: testAccPPPProfileEncryptionConfig("required"),
						Check:  testCheckPPPProfileRequired(),
					},
				},
			})

		})
	}
}

// RouterOS knows only required, which the error for the word of the upstream
// provider names. No attribute without required takes it.
func TestPPPProfileRequire(t *testing.T) {
	r := Provider().ResourcesMap["routeros_ppp_profile"]
	for attr, required := range map[string]bool{"use_encryption": true, "use_ipv6": true, "use_mpls": true, "use_compression": false, "use_upnp": false} {
		for word, ok := range map[string]bool{"required": required, "default": true, "yes": true, "no": true, "require": false, "req": false} {
			diags := r.Validate(terraform.NewResourceConfigRaw(map[string]any{"name": "n", attr: word}))
			if ok && len(diags) > 0 || !ok && !diags.HasError() {
				t.Errorf("%s = %q: %v, want it taken: %v", attr, word, diags, ok)
			}
			if word == "require" && required && !strings.Contains(fmt.Sprint(diags), `"required"`) {
				t.Errorf("%s: the error does not name the word: %v", attr, diags)
			}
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
