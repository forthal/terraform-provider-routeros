package routeros

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// A removed disabled = true turns an item on, on the router, too, and a removed disabled = false turns a client off. One of
// each kind: the lifecycle tests have the others.
func TestAccItemsGoOnAndOff(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	// mark is the name or the comment of an item: two interfaces cannot share one.
	mark := func(resource string) string { return "goes-" + strings.TrimPrefix(resource, "routeros_") }
	items := []struct {
		resource, menu, lines string
		field                 string // that has the mark
		off                   bool   // A new one is off.
	}{
		// Nothing of these matches or reaches anything: the addresses are for documentation.
		{"routeros_ip_firewall_filter", "/ip/firewall/filter", "chain = \"goes-on\"\n  action = \"accept\"\n  comment = %q", "comment", false},
		{"routeros_ip_firewall_nat", "/ip/firewall/nat", "chain = \"goes-on\"\n  action = \"accept\"\n  comment = %q", "comment", false},
		{"routeros_ip_route", "/ip/route", "dst_address = \"198.51.100.0/24\"\n  gateway = \"192.0.2.1\"\n  comment = %q", "comment", false},
		{"routeros_ip_address", "/ip/address", "address = \"192.0.2.9/32\"\n  interface = \"lo\"\n  comment = %q", "comment", false},
		{"routeros_interface_vlan", "/interface/vlan", "name = %q\n  interface = \"ether1\"\n  vlan_id = 3999", "name", false},
		{"routeros_system_user", "/user", "name = %q\n  group = \"read\"\n  address = [\"192.0.2.9/32\"]\n  password = \"Not-for-login-1\"", "name", false},
		{"routeros_ppp_secret", "/ppp/secret", "name = %q\n  password = \"Not-for-login-1\"", "name", false},
		{"routeros_wifi_security", "/interface/wifi/security", "name = %q", "name", false},
		{"routeros_routing_filter_rule", "/routing/filter/rule", "chain = \"goes-on\"\n  rule = \"accept\"\n  comment = %q", "comment", false},
		{"routeros_interface_pppoe_client", "/interface/pppoe-client", "name = %q\n  interface = [routeros_interface_vlan.test.name]\n  user = \"a\"", "name", true},
	}
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			config := func(line bool) string {
				all := providerConfig
				for _, item := range items {
					disabled := ""
					if line {
						disabled = fmt.Sprintf("disabled = %v", !item.off)
					}
					all += fmt.Sprintf("\nresource %q \"test\" {\n  "+item.lines+"\n  %s\n}\n", item.resource, mark(item.resource), disabled)
				}
				return all
			}
			onRouter := func(line bool) resource.TestCheckFunc {
				return func(*terraform.State) error {
					for _, item := range items {
						got, err := testReadItem(item.menu, []string{item.field + "=" + mark(item.resource)})
						if err != nil {
							return err
						}
						if off := BoolFromMikrotikJSON(got[KeyDisabled]); off != (line != item.off) {
							return fmt.Errorf("%s: the item is off: %v, and its line is there: %v", item.menu, off, line)
						}
					}
					return nil
				}
			}
			var updates []plancheck.PlanCheck
			for _, item := range items {
				updates = append(updates, plancheck.ExpectResourceAction(item.resource+".test", plancheck.ResourceActionUpdate))
			}
			testWithUsed(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
				{Config: config(true), Check: onRouter(true)},
				{Config: config(false), Check: onRouter(false), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updates,
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			}})
		})
	}
}
