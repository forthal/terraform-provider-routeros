package routeros

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testIpTrafficFlowIpfix = "routeros_ip_traffic_flow_ipfix.test"

// Every bool of the menu as false and as true, then left out: the router keeps
// the value.
func TestAccIpTrafficFlowIpfixTest_basic(t *testing.T) {
	const path = "/ip/traffic-flow/ipfix"
	fields := upgradedBools[path]
	keys := make([]string, len(fields))
	for i, f := range fields {
		keys[i] = SnakeToKebab(f)
	}
	testRestoreItem(t, path, nil, keys...)

	config := func(value string, left ...string) string {
		var b strings.Builder
		for _, f := range fields {
			if !slices.Contains(left, f) {
				fmt.Fprintf(&b, "  %s = %s\n", f, value)
			}
		}
		return providerConfig + "\nresource \"routeros_ip_traffic_flow_ipfix\" \"test\" {\n" + b.String() + "}\n"
	}
	check := func(value string) resource.TestCheckFunc {
		checks := []resource.TestCheckFunc{
			testResourcePrimaryInstanceId(testIpTrafficFlowIpfix),
			func(*terraform.State) error {
				item, err := testReadItem(path, nil)
				if err != nil {
					return err
				}
				for _, k := range keys {
					if item[k] != value {
						return fmt.Errorf("%s on the router: %q, want %q", k, item[k], value)
					}
				}
				return nil
			},
		}
		for _, f := range fields {
			checks = append(checks, resource.TestCheckResourceAttr(testIpTrafficFlowIpfix, f, value))
		}
		return resource.ComposeTestCheckFunc(checks...)
	}

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("false"), Check: check("false")},
					{Config: config("true"), Check: check("true")},
					// "true" is the same to Terraform.
					{Config: config(`"true"`), PlanOnly: true},
					{Config: config("true", "nat_events", "bytes"), PlanOnly: true},
				},
			})
		})
	}
}
