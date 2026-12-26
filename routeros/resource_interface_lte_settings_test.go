package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The two settings that the common test leaves at their defaults, as they change what a modem
// does: a CHR has none, so nothing happens there. Left out, both go back.
func TestAccInterfaceLteSettingsWithoutModem(t *testing.T) {
	const path = "/interface/lte/settings"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireCHR(t, "it can take the modem of a real router away")
			testSetTransportEnv(t, name)
			testRestoreItem(t, path, nil, "mode", "firmware-path")
			var steps []resource.TestStep
			for i, mode := range []string{"serial", "user", "mbim"} {
				firmware := fmt.Sprintf("t068-%d", i)
				steps = append(steps, resource.TestStep{
					Config: providerConfig + fmt.Sprintf(`
resource "routeros_interface_lte_settings" "test" {
  mode          = %q
  firmware_path = %q
}
`, mode, firmware),
					Check: resource.ComposeTestCheckFunc(
						testCheckMenuValue(path, "mode", mode),
						testCheckMenuValue(path, "firmware-path", firmware),
					),
				})
			}
			steps = append(steps, resource.TestStep{
				Config: providerConfig + `resource "routeros_interface_lte_settings" "test" {}`,
				Check: resource.ComposeTestCheckFunc(
					testCheckMenuValue(path, "mode", "auto"),
					testCheckMenuValue(path, "firmware-path", "firmware"),
				),
			})
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps:                    steps,
			})
		})
	}
}
