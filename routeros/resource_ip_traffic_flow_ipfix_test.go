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

// Every bool of the menu from false to true and back. One that is left out
// keeps its value on the router, also while the others change.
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
	// check: every field has the value, and the ones in left the other one.
	check := func(value string, left ...string) resource.TestCheckFunc {
		want := func(field string) string {
			if slices.Contains(left, field) {
				return map[string]string{"true": "false", "false": "true"}[value]
			}
			return value
		}
		checks := []resource.TestCheckFunc{
			testResourcePrimaryInstanceId(testIpTrafficFlowIpfix),
			func(*terraform.State) error {
				item, err := testReadItem(path, nil)
				if err != nil {
					return err
				}
				for i, k := range keys {
					if item[k] != want(fields[i]) {
						return fmt.Errorf("%s on the router: %q, want %q", k, item[k], want(fields[i]))
					}
				}
				return nil
			},
		}
		for _, f := range fields {
			checks = append(checks, resource.TestCheckResourceAttr(testIpTrafficFlowIpfix, f, want(f)))
		}
		return resource.ComposeTestCheckFunc(checks...)
	}

	half := fields[:len(fields)/2]
	otherHalf := fields[len(fields)/2:]
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("false"), Check: check("false")},
					{Config: config("false", fields...), PlanOnly: true},
					{Config: config("true", half...), Check: check("true", half...)},
					{Config: config("true"), Check: check("true")},
					// "true" is the same to Terraform.
					{Config: config(`"true"`), PlanOnly: true},
					{Config: config("true", fields...), PlanOnly: true},
					{Config: config("false", otherHalf...), Check: check("false", otherHalf...)},
					{Config: config("false"), Check: check("false")},
				},
			})
		})
	}
}
