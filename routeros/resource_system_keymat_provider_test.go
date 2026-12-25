package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testSystemKeymatProvider = "routeros_system_keymat_provider.test"

func TestAccSystemKeymatProviderTest_hkdf(t *testing.T) {
	const path = "/system/keymat-provider"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/system/keymat-provider", "routeros_system_keymat_provider"),
				Steps: []resource.TestStep{
					{
						// RouterOS writes the secret in upper case, which must not show as a change.
						Config: testAccSystemKeymatProviderConfig(`name = "t028-hkdf"
type = "hkdf"
key_size = 128
hkdf_hash = "sha256"
hkdf_secret = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testSystemKeymatProvider),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "type", "hkdf"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "key-size", "128"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "hkdf-hash", "sha256"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "hkdf-secret",
								"00112233445566778899AABBCCDDEEFF00112233445566778899AABBCCDDEEFF"),
						),
					},
					{
						ResourceName:      testSystemKeymatProvider,
						ImportState:       true,
						ImportStateId:     "t028-hkdf",
						ImportStateVerify: true,
					},
					{
						Config: testAccSystemKeymatProviderConfig(`name = "t028-hkdf2"
type = "hkdf"
key_size = 256
hkdf_hash = "sha512"
disabled = true`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "name", "t028-hkdf2"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "key-size", "256"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "hkdf-hash", "sha512"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "disabled", "true"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "hkdf-secret",
								"00112233445566778899AABBCCDDEEFF00112233445566778899AABBCCDDEEFF"),
						),
					},
				},
			})
		})
	}
}

func TestAccSystemKeymatProviderTest_qkd(t *testing.T) {
	const path = "/system/keymat-provider"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/system/keymat-provider", "routeros_system_keymat_provider"),
				Steps: []resource.TestStep{
					{
						// "ssl" is a certificate of the test router.
						Config: testAccSystemKeymatProviderConfig(`name = "t028-qkd"
type = "qkd"
disabled = true
qkd_address = "192.0.2.2"
qkd_kme_id = "kme1"
qkd_peer_sae_id = "sae1"
qkd_certificate = "ssl"
qkd_cache_size = 8`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "type", "qkd"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-address", "192.0.2.2"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-kme-id", "kme1"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-peer-sae-id", "sae1"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-certificate", "ssl"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-cache-size", "8"),
						),
					},
					{
						ResourceName:      testSystemKeymatProvider,
						ImportState:       true,
						ImportStateId:     "name=t028-qkd",
						ImportStateVerify: true,
					},
					{
						Config: testAccSystemKeymatProviderConfig(`name = "t028-qkd"
type = "qkd"
qkd_address = "192.0.2.3"
qkd_cache_size = 4`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-address", "192.0.2.3"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-cache-size", "4"),
							testCheckRouterItemAttr(testSystemKeymatProvider, path, "qkd-certificate", "ssl"),
						),
					},
				},
			})
		})
	}
}

func testAccSystemKeymatProviderConfig(attributes string) string {
	return providerConfig + `
resource "routeros_system_keymat_provider" "test" {
` + attributes + `
}
`
}
