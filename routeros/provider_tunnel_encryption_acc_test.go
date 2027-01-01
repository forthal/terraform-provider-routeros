package routeros

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// On RouterOS: the secret goes with its line, and the line that turns the fast path off in the same write, which RouterOS takes
// in whatever order the fields come. The lifecycle tests have the tunnels without a fast path.
func TestAccTunnelEncryptionOff(t *testing.T) {
	for resourceName, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		if !slices.Contains(fastPathOrIpsec, path) {
			continue
		}
		for _, name := range testNames {
			t.Run(resourceName+"/"+name, func(t *testing.T) {
				config := func(lines string) string {
					return fmt.Sprintf("%s\nresource %q \"test\" {\n  disabled = true\n  %s\n  %s\n}\n", providerConfig, resourceName, tunnelArguments(path), lines)
				}
				has := func(secret bool) resource.TestCheckFunc {
					return func(*terraform.State) error {
						item, err := testReadItem(path, []string{"name=branch"})
						if err != nil {
							return err
						}
						if got := item["ipsec-secret"] != ""; got != secret {
							return fmt.Errorf("the router has a secret: %v, want %v", got, secret)
						}
						if BoolFromMikrotikJSON(item["allow-fast-path"]) == secret {
							return fmt.Errorf("allow-fast-path is %q, and the router has a secret: %v", item["allow-fast-path"], secret)
						}
						return nil
					}
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, resourceName),
					Steps: []resource.TestStep{
						{Config: config("ipsec_secret = \"lifecycle-Test-1\"\n  allow_fast_path = false"), Check: has(true)},
						{Config: config(""), Check: has(false), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(resourceName+".test", plancheck.ResourceActionUpdate)}}},
					},
				})
			})
		}
	}
}
