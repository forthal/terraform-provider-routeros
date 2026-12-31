package routeros

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// On RouterOS: the secret goes with its line. Where the tunnel has a fast path, the line that turns it off goes in the same
// write, which RouterOS has to take in whatever order the fields come: three times, as the clients send them in any order.
func TestAccTunnelEncryptionOff(t *testing.T) {
	for resourceName, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		hidden := slices.Contains(hiddenWhenLeftOut(r.Schema), KeyIpsecSecret)
		if _, sets := resetsOf(r.Schema)[KeyIpsecSecret]; encryptedTunnels[path] == "" || hidden && !sets {
			continue
		}
		fast := slices.Contains(fastPathOrIpsec, path)
		for _, name := range testNames {
			t.Run(resourceName+"/"+name, func(t *testing.T) {
				config := func(lines string) string {
					return fmt.Sprintf("%s\nresource %q \"test\" {\n  disabled = true\n  %s\n  %s\n}\n", providerConfig, resourceName, tunnelArguments(path), lines)
				}
				encrypted := "ipsec_secret = \"lifecycle-Test-1\""
				if fast {
					encrypted += "\n  allow_fast_path = false"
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
						if fast && BoolFromMikrotikJSON(item["allow-fast-path"]) == secret {
							return fmt.Errorf("allow-fast-path is %q, and the router has a secret: %v", item["allow-fast-path"], secret)
						}
						return nil
					}
				}
				var steps []resource.TestStep
				for range 3 {
					steps = append(steps,
						resource.TestStep{Config: config(encrypted), Check: has(true)},
						resource.TestStep{Config: config(""), Check: has(false), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(resourceName+".test", plancheck.ResourceActionUpdate)}}})
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, resourceName),
					Steps:                    steps,
				})
			})
		}
	}
}
