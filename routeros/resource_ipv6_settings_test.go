package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// The lifecycle test leaves these three as they are (`careful` of the own part), as they can take a connection over IPv6
// away. This one needs a router that the tests reach over IPv4: a removed line has to bring IPv6 back.
func TestAccIpv6SettingsTurnedOff(t *testing.T) {
	const address, path = "routeros_ipv6_settings.test", "/ipv6/settings"
	config := func(lines string) string {
		return providerConfig + "\nresource \"routeros_ipv6_settings\" \"test\" {\n" + lines + "}\n"
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRestoreItem(t, path, nil, "disable-ipv6", "disable-link-local-address", "forward")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: config("  disable_ipv6 = true\n  disable_link_local_address = true\n  forward = false\n"),
						Check: resource.ComposeTestCheckFunc(
							testCheckMenuValue(path, "disable-ipv6", "true"),
							testCheckMenuValue(path, "disable-link-local-address", "true"),
							testCheckMenuValue(path, "forward", "false"),
						),
					},
					{
						Config: config(""),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
						}},
						Check: resource.ComposeTestCheckFunc(
							testCheckMenuValue(path, "disable-ipv6", "false"),
							testCheckMenuValue(path, "disable-link-local-address", "false"),
							testCheckMenuValue(path, "forward", "true"),
						),
					},
				},
			})
		})
	}
}
