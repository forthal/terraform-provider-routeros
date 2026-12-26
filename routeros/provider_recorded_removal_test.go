package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The rules with a log whose removal the provider hides, and the start of one.
var rulesWithHiddenLog = map[string]string{
	"routeros_interface_bridge_filter": "chain = \"forward\"\n  action = \"accept\"",
	"routeros_ip_firewall_filter":      "chain = \"forward\"\n  action = \"accept\"",
	"routeros_ip_firewall_nat":         "chain = \"srcnat\"\n  action = \"accept\"",
	"routeros_ip_firewall_raw":         "chain = \"prerouting\"\n  action = \"accept\"",
	"routeros_ipv6_firewall_nat":       "chain = \"srcnat\"\n  action = \"accept\"",
}

// A log that was in the configuration is turned off when it is removed, and one
// that was never there stays as it is on the router.
func TestRemovedLog(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(rulesWithHiddenLog)) {
		t.Run(name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{})
			path := testAccProvider.ResourcesMap[name].Schema[MetaResourcePath].Default.(string)
			rule := func(args ...string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n  %s\n}\n", name, rulesWithHiddenLog[name], strings.Join(args, "\n  "))
			}
			const on, off, note, other = "log = true", "log = false", `comment = "a"`, `comment = "b"`
			tf := testTerraform{t, t.TempDir()}
			onRouter := func(want string) {
				t.Helper()
				f.mu.Lock()
				defer f.mu.Unlock()
				if got := f.menus[path][0]["log"]; got != want {
					t.Errorf("log on the router is %q, want %q", got, want)
				}
			}
			byHand := func(v string) {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.menus[path][0]["log"] = v
			}
			const removal, none = "log = true -> false", "No changes"
			plan := func(config string, want ...string) {
				t.Helper()
				tf.contains(tf.run(NewProviderServer, config, "plan"), append(want, "!Warning")...)
			}
			apply := func(config string, want ...string) {
				t.Helper()
				tf.contains(tf.run(NewProviderServer, config, "apply -auto-approve"), want...)
			}

			// Removed, and then turned on by hand.
			apply(rule(on, note), "1 added")
			onRouter("yes")
			plan(rule(on, note), none)
			plan(rule(note), removal, "1 to change")
			apply(rule(note), "1 changed")
			onRouter("no")
			plan(rule(note), none)
			byHand("yes")
			plan(rule(note), none)
			apply(rule(other), "1 changed", "!log")
			onRouter("yes")

			// Removed, together with another change.
			apply(rule(off, other), "1 changed")
			onRouter("no")
			apply(rule(on, other), "1 changed")
			apply(rule(note), removal, "1 changed")
			onRouter("no")

			// Turned off by hand before.
			apply(rule(on, note), "1 changed")
			byHand("no")
			plan(rule(note), none)
			apply(rule(other), "1 changed", "!log")
			byHand("yes")
			plan(rule(other), none)

			// ignore_changes is for what others set, also after it is gone.
			const ignore = "lifecycle { ignore_changes = [log] }"
			apply(rule(note, ignore), "1 changed", "!log")
			plan(rule(note), none)

			// The router refuses the change: the next plan has it again.
			apply(rule(off, note), "1 changed")
			apply(rule(on, note), "1 changed")
			f.mu.Lock()
			f.refuses["log=no"] = "not now"
			f.mu.Unlock()
			tf.contains(tf.run(NewProviderServer, rule(note), "!apply -auto-approve"), "not now")
			onRouter("yes")
			f.mu.Lock()
			delete(f.refuses, "log=no")
			f.mu.Unlock()
			plan(rule(note), removal)
			apply(rule(note), "1 changed")
			onRouter("no")

			// A state of a release before this: nothing until a change was applied.
			apply(rule(note), none)
			tf.run(NewProviderServer, rule(note), "destroy -auto-approve")
			tf.run(released, rule(on, note), "apply -auto-approve")
			plan(rule(note), none)
			apply(rule(on, other), "1 changed")
			plan(rule(other), removal)

			// Nor is an import a record.
			id := f.menus[path][0][".id"]
			tf.run(NewProviderServer, rule(other), "state rm "+name+".test")
			tf.run(NewProviderServer, rule(other), "import "+name+".test "+id)
			plan(rule(other), "!log")
			onRouter("yes")
		})
	}
}

// The same on a router: it takes the no, and reports it or nothing.
func TestAccRemovedLog(t *testing.T) {
	for _, rule := range slices.Sorted(maps.Keys(rulesWithHiddenLog)) {
		for _, name := range testNames {
			t.Run(rule+"/"+name, func(t *testing.T) {
				path := testAccProvider.ResourcesMap[rule].Schema[MetaResourcePath].Default.(string)
				config := func(args string) string {
					// Disabled: it matches everything.
					return fmt.Sprintf("%s\nresource %q \"test\" {\n  %s\n  comment = \"t058\"\n  disabled = true\n  %s\n}\n",
						providerConfig, rule, rulesWithHiddenLog[rule], args)
				}
				id := ""
				logs := func(want bool) resource.TestCheckFunc {
					return func(s *terraform.State) error {
						var item MikrotikItem
						if err := testCheckResourceExists(rule+".test", path, &item)(s); err != nil {
							return err
						}
						id = item[Id.String()]
						if got := BoolFromMikrotikJSON(item["log"]); got != want {
							return fmt.Errorf("log on the router is %q, want %v", item["log"], want)
						}
						return nil
					}
				}
				byHand := func() {
					c, closeClient, err := testRouterClient()
					if err != nil {
						t.Fatal(err)
					}
					defer closeClient()
					if _, err := UpdateItem(&ItemId{Id, id}, path, MikrotikItem{"log": "yes"}, c); err != nil {
						t.Fatal(err)
					}
				}
				plans := func(checks ...plancheck.PlanCheck) resource.ConfigPlanChecks {
					return resource.ConfigPlanChecks{PreApply: checks}
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, rule),
					Steps: []resource.TestStep{
						{Config: config("log = true"), Check: logs(true)},
						{Config: config(""), Check: logs(false),
							ConfigPlanChecks: plans(plancheck.ExpectResourceAction(rule+".test", plancheck.ResourceActionUpdate))},
						{Config: config(""), Check: logs(false), ConfigPlanChecks: plans(plancheck.ExpectEmptyPlan())},
						{PreConfig: byHand, Config: config(""), Check: logs(true), ConfigPlanChecks: plans(plancheck.ExpectEmptyPlan())},
					},
				})
			})
		}
	}
}
