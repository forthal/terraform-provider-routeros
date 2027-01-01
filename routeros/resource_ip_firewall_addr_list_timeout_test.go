package routeros

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// An entry with a timeout is a dynamic one, and nothing makes it a permanent one: RouterOS refuses an empty timeout, and an
// unset and 0s leave the entry dynamic (replacedWithout). So the removal of the line replaces the entry, and so does an
// empty text, which RouterOS refuses for a new entry, too: the provider never sends one.
func TestAccAddrListTimeoutRemoved(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	menus := map[string]struct{ path, address string }{
		"routeros_ip_firewall_addr_list":   {"/ip/firewall/address-list", "192.0.2.77"},
		"routeros_ipv6_firewall_addr_list": {"/ipv6/firewall/address-list", "2001:db8::77/128"},
	}
	for _, transport := range testNames {
		for typ, menu := range menus {
			t.Run(transport+"/"+typ, func(t *testing.T) {
				testAccPreCheck(t)
				testSetTransportEnv(t, transport)
				config := func(line string) string {
					return providerConfig + fmt.Sprintf("resource %q \"t\" {\n  list    = \"t-timeout\"\n  address = %q\n  %s\n}\n", typ, menu.address, line)
				}
				router := func(dynamic string, timeout bool) resource.TestCheckFunc {
					return func(*terraform.State) error {
						item, err := testReadItem(menu.path, []string{"list=t-timeout"})
						if err != nil {
							return err
						}
						if _, has := item["timeout"]; item["dynamic"] != dynamic || has != timeout {
							return fmt.Errorf("the router has %v", item)
						}
						return nil
					}
				}
				action := func(a plancheck.ResourceActionType) resource.ConfigPlanChecks {
					return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(typ+".t", a)}}
				}
				resource.Test(t, resource.TestCase{
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(menu.path, typ),
					Steps: []resource.TestStep{
						{Config: config(`timeout = "10m"`), Check: router("true", true)},
						{Config: config(""), ConfigPlanChecks: action(plancheck.ResourceActionReplace), Check: router("false", false)},
						{Config: config(`timeout = "10m"`), ConfigPlanChecks: action(plancheck.ResourceActionUpdate), Check: router("true", true)},
						{Config: config(`timeout = ""`), ConfigPlanChecks: action(plancheck.ResourceActionReplace), Check: router("false", false)},
						{Config: config(`timeout = ""`), PlanOnly: true},
						{Config: config(""), ConfigPlanChecks: action(plancheck.ResourceActionNoop), Check: router("false", false)},
						{Config: config(""), Destroy: true},
						{Config: config(`timeout = ""`), ConfigPlanChecks: action(plancheck.ResourceActionCreate), Check: router("false", false)},
					},
				})
			})
		}
	}
	testWithClients(t, func(t *testing.T, c Client) {
		for _, menu := range menus {
			t.Run(menu.path[1:]+" add with an empty timeout", func(t *testing.T) {
				res, err := CreateItem(t.Context(), MikrotikItem{"list": "t-timeout", "address": menu.address, "timeout": ""}, menu.path, c)
				if err == nil {
					_ = DeleteItem(&ItemId{Id, res.GetID(Id)}, menu.path, c)
					t.Errorf("RouterOS takes it: %v", res)
				}
			})
			for _, set := range []struct {
				item    MikrotikItem
				refused bool
			}{{MikrotikItem{"timeout": ""}, true}, {MikrotikItem{"!timeout": ""}, false}, {MikrotikItem{"timeout": "0s"}, false}} {
				t.Run(fmt.Sprint(menu.path[1:], set.item), func(t *testing.T) {
					id := testAddItem(t, c, menu.path, MikrotikItem{"list": "t-timeout", "address": menu.address, "timeout": "10m"})
					if _, err := UpdateItem(&ItemId{Id, id}, menu.path, set.item, c); (err != nil) != set.refused {
						t.Errorf("refused is %t, want %t: %v", err != nil, set.refused, err)
					}
					items, err := ReadItems(&ItemId{Id, id}, menu.path, c)
					if err != nil || len(*items) != 1 {
						t.Fatalf("%v, %v", items, err)
					}
					if (*items)[0]["dynamic"] != "true" {
						t.Errorf("RouterOS makes the entry permanent, so that the plan need not replace it: %v", (*items)[0])
					}
				})
			}
		}
	})
}
