package routeros

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	terraformsdk "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAppYAML is an app whose image nobody has: it is at an address of the documentation (RFC 5737).
const testAppYAML = "name: t068\ndescr: One\nservices:\n  web:\n    image: 192.0.2.1/t068:1\n"

// An app that is removed and then created again under the same name: the next plan is empty, as
// after the first time. It is off all along, so it has no data.
func TestAccAppContainerCreatedAgain(t *testing.T) {
	testRequireDeviceMode(t, "container")
	const app = "routeros_app.test"
	config := providerConfig + fmt.Sprintf(`
resource "routeros_app" "test" {
  disabled  = true
  network   = "internal"
  use_https = false
  yaml      = %q
}
`, testAppYAML)
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			created := resource.TestStep{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(app, "name", "t068"),
					resource.TestCheckResourceAttr(app, "custom", "true"),
					testCheckRouterItemAttr(app, "/app", "disabled", "true"),
				),
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/app", "routeros_app"),
				Steps:                    []resource.TestStep{created, {Config: providerConfig}, created},
			})
		})
	}
}

// An app that was added without disabled is off: a removed disabled = false turns one off (provider_items_on.go).
func TestAccAppContainerNewIsOff(t *testing.T) {
	testRequireDeviceMode(t, "container")
	testRequireCHR(t, "it adds an app, and a release that turns it on would load its image")
	testWithClients(t, func(t *testing.T, c Client) {
		testAdd(t, c, "/app", MikrotikItem{"yaml": testAppYAML, "network": "internal", "use-https": "no"})
		app, err := testReadItem("/app", []string{"name=t068"})
		if err != nil {
			t.Fatal(err)
		}
		if app[KeyDisabled] != "true" {
			t.Errorf("a new app has disabled = %q, want true", app[KeyDisabled])
		}
	})
}

// What clears the arguments of an app, for make check-container: TestAccClearFields runs on
// routers that take no app.
func TestAccAppContainerClearFields(t *testing.T) {
	testRequireDeviceMode(t, "container")
	testRequireCHR(t, "it writes every value to an app, which a real router can have a use for")
	testWithClients(t, func(t *testing.T, c Client) {
		for _, menu := range clearedMenus {
			if menu.path == "/app" {
				testClearMenu(t, c, menu)
			}
		}
	})
}

// What RouterOS does with the environment of an app: an add drops it, a new YAML text clears it, also one in the
// same write, and so does an empty value (7.24.8, 7.25.3 and 7.26rc4). So the provider writes it on its own after the add.
func TestAccAppContainerEnvironment(t *testing.T) {
	testRequireDeviceMode(t, "container")
	const one, two = "web:ONE=1", "web:ONE=1,web:TWO=2"
	other := strings.Replace(testAppYAML, "descr: One", "descr: Two", 1)
	testWithClients(t, func(t *testing.T, c Client) {
		id := &ItemId{Id, testAddItem(t, c, "/app", MikrotikItem{"disabled": "yes", "yaml": testAppYAML, "environment": one})}
		// after writes, and tells what the app has then.
		after := func(item MikrotikItem) string {
			_, err := UpdateItem(id, "/app", item, c)
			if err != nil {
				return clearError(err)
			}
			items, err := ReadItems(id, "/app", c)
			if err != nil || len(*items) != 1 {
				return fmt.Sprintf("not read: %v", err)
			}
			return fmt.Sprintf("%q", (*items)[0]["environment"])
		}
		ask := func(name, format string, args ...any) {
			t.Run(name, func(t *testing.T) { testAnswer(t, format, args...) })
		}
		ask("add", "the add had %s: %s; the same in a set: %s; two: %s", one, after(MikrotikItem{"disabled": "yes"}),
			after(MikrotikItem{"environment": one}), after(MikrotikItem{"environment": two}))
		ask("yaml", "a new YAML text alone: %s; with the environment: %s; the environment with the network: %s",
			after(MikrotikItem{"yaml": other}), after(MikrotikItem{"yaml": testAppYAML, "environment": one}),
			after(MikrotikItem{"network": "internal", "environment": two}))
		var ways []string
		for _, way := range []string{"unset", "empty", "none"} {
			item, _ := clearItem(way, "environment", "")
			ways = append(ways, fmt.Sprintf("%s: %s, then %s", way, after(MikrotikItem{"environment": one}), after(item)))
		}
		ask("clear", "%s", strings.Join(ways, "; "))
	})
}

// A new YAML text replaces an app, and an environment that only the router has would go with the old one: the plan is
// refused, and the app stays as it was. With one in the configuration the new app has that.
func TestAccAppContainerEnvironmentReplaced(t *testing.T) {
	testRequireDeviceMode(t, "container")
	const app = "routeros_app.test"
	config := func(descr, environment string) string {
		return providerConfig + fmt.Sprintf("resource \"routeros_app\" \"test\" {\n  disabled = true\n  yaml     = %q\n%s}\n",
			strings.Replace(testAppYAML, "descr: One", "descr: "+descr, 1), environment)
	}
	byHand := func(t *testing.T) {
		t.Helper()
		item, err := testReadItem("/app", []string{"name=t068"})
		if err == nil {
			err = testSet("/app", MikrotikItem{".id": item[".id"], "environment": "web:ONE=1"})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	has := func(environment, descr string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr(app, "/app", "environment", environment),
			testCheckRouterItemAttr(app, "/app", "description", descr),
			testCheckRouterItemAttr(app, "/app", "name", "t068"),
		)
	}
	replaced := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(app, plancheck.ResourceActionReplace)}}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/app", "routeros_app"),
				Steps: []resource.TestStep{
					{Config: config("One", ""), Check: has("", "One")},
					{PreConfig: func() { byHand(t) }, Config: config("Two", ""), ExpectError: regexp.MustCompile(`would\s+not\s+have\s+the\s+environment`)},
					{Config: config("One", ""), Check: has("web:ONE=1", "One")},
					{Config: config("Three", "  environment = [\"web:TWO=2\"]\n"), Check: has("web:TWO=2", "Three"), ConfigPlanChecks: replaced},
					{Config: config("Three", ""), Check: has("", "Three")},
				},
			})
		})
	}
}

// What RouterOS does with a YAML text for an app that is there: it goes on with the image and the command of the text
// before, also when the app was off all along. When this shows the new ones, RouterOS has changed, and a new text could be
// written in place. The provider replaces the app, so that it has the new ones.
func TestAccAppContainerNewText(t *testing.T) {
	testRequireDeviceMode(t, "container")
	const app = "routeros_app.test"
	text := func(n string) string {
		return "name: t055\ndescr: Text " + n + "\nservices:\n  web:\n    image: 192.0.2.1/t055:" + n + "\n    command: /bin/run" + n + "\n"
	}
	// line is the part of container-command-lines with the image and the command.
	line := func(item MikrotikItem) string {
		_, line, _ := strings.Cut(item["container-command-lines"], "192.0.2.1/")
		return line
	}
	t.Run("in place", func(t *testing.T) {
		testWithClients(t, func(t *testing.T, c Client) {
			id := &ItemId{Id, testAddItem(t, c, "/app", MikrotikItem{"disabled": "yes", "yaml": text("1")})}
			has := func() string {
				t.Helper()
				items, err := ReadItems(id, "/app", c)
				if err != nil || len(*items) != 1 {
					t.Fatalf("%v, %v", items, err)
				}
				return line((*items)[0])
			}
			got := []string{has()}
			for _, n := range []string{"2", "3"} {
				if _, err := UpdateItem(id, "/app", MikrotikItem{"yaml": text(n)}, c); err != nil {
					t.Fatal(err)
				}
				got = append(got, has())
			}
			testAnswer(t, "with the text 1 the app has %q, then with 2 %q, and with 3 %q", got[0], got[1], got[2])
			if want := []string{"t055:1:/bin/run1", "t055:1:/bin/run1", "t055:2:/bin/run2"}; !slices.Equal(got, want) {
				t.Errorf("RouterOS has %q after the texts 1, 2 and 3, and had %q", got, want)
			}
		})
	})
	t.Run("a name in use, and a broken text", func(t *testing.T) {
		testWithClients(t, func(t *testing.T, c Client) {
			name := func(text string) string {
				items, err := ReadItems(&ItemId{Id, testAddItem(t, c, "/app", MikrotikItem{"disabled": "yes", "yaml": text})}, "/app", c)
				if err != nil || len(*items) != 1 {
					t.Fatalf("%v, %v", items, err)
				}
				return (*items)[0]["name"]
			}
			first, second, broken := name(text("1")), name(text("2")), name("name: [t055\nservices")
			testAnswer(t, "two apps with one name are %q and %q; one with a text that is no YAML is %q", first, second, broken)
			if first != "t055" || second != "t055-2" {
				t.Errorf("two apps with the name t055 are %q and %q, and were t055 and t055-2", first, second)
			}
			// The provider compares the name as it is written (appNameTaken).
			for _, want := range []string{"1.10", "0123", "True", "null"} {
				if got := name(strings.Replace(text("1"), "t055\n", want+"\n", 1)); got != want {
					t.Errorf("name: %s makes an app with the name %q", want, got)
				}
			}
		})
	})
	for _, name := range testNames {
		t.Run("replaced, "+name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			step := func(n string) resource.TestStep {
				return resource.TestStep{
					Config: providerConfig + fmt.Sprintf("resource \"routeros_app\" \"test\" {\n  disabled = true\n  yaml     = %q\n}\n", text(n)),
					Check: func(*terraform.State) error {
						item, err := testReadItem("/app", []string{"name=t055"})
						if want := "t055:" + n + ":/bin/run" + n; err == nil && line(item) != want {
							err = fmt.Errorf("the app has %q, want %q", line(item), want)
						}
						return err
					},
				}
			}
			second := step("2")
			second.ConfigPlanChecks = resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(app, plancheck.ResourceActionReplace)}}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/app", "routeros_app"),
				Steps:                    []resource.TestStep{step("1"), second},
			})
		})
	}
}

// The apps of the MikroTik catalog: whether the router has them in the list, and what an app with such a name is called.
func TestAccAppContainerCatalog(t *testing.T) {
	testRequireDeviceMode(t, "container")
	testWithClients(t, func(t *testing.T, c Client) {
		apps, err := ReadItems(nil, "/app", c)
		if err != nil {
			t.Fatal(err)
		}
		catalog := slices.DeleteFunc(slices.Clone(*apps), func(app MikrotikItem) bool { return BoolFromMikrotikJSON(app["custom"]) })
		if len(catalog) == 0 {
			testAnswer(t, "the router has no app of a catalog in %d apps", len(*apps))
			return
		}
		name := catalog[0]["name"]
		id := testAddItem(t, c, "/app", MikrotikItem{"disabled": "yes", "yaml": strings.Replace(testAppYAML, "t068\n", name+"\n", 1)})
		items, err := ReadItems(&ItemId{Id, id}, "/app", c)
		if err != nil || len(*items) != 1 {
			t.Fatalf("%v, %v", items, err)
		}
		testAnswer(t, "the router has %d apps of a catalog, such as %q with custom=%q; one of one's own with this name is %q",
			len(catalog), name, catalog[0]["custom"], (*items)[0]["name"])
		if err := appNameTaken("name: "+name+"\n", id, *apps); err == nil || !strings.Contains(err.Error(), "from a catalog") {
			t.Errorf("the provider takes the name %q: %v", name, err)
		}
	})
}

// What a login without the policy sensitive sees of an app. When it does not see the YAML text, an import with it has no
// text, and the plan must not replace the app for the one in the configuration.
func TestAccAppContainerHidden(t *testing.T) {
	testRequireDeviceMode(t, "container")
	testRequireCHR(t, "it adds a user")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			added, err := CreateItem(t.Context(), MikrotikItem{"disabled": "yes", "yaml": testAppYAML}, "/app", c)
			if err != nil {
				t.Fatal(err)
			}
			id := &ItemId{Id, added.GetID(Id)}
			t.Cleanup(func() { // Terraform has removed it, when it had the app.
				if items, err := ReadItems(id, "/app", c); err != nil && !errors.Is(err, errorNoLongerExists) {
					t.Error(err)
				} else if err == nil && len(*items) > 0 {
					if err := DeleteItem(id, "/app", c); err != nil {
						t.Errorf("removing the app: %v", err)
					}
				}
			})
			if _, err := UpdateItem(id, "/app", MikrotikItem{"environment": "web:ONE=1"}, c); err != nil {
				t.Fatal(err)
			}
			low := testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
			items, err := ReadItems(id, "/app", low)
			if err != nil || len(*items) != 1 {
				t.Fatalf("%v, %v", items, err)
			}
			shows := func(field, value string) string {
				switch got := (*items)[0][field]; got {
				case hiddenSecret:
					return "hidden"
				case value:
					return "shown"
				case "":
					return "left out"
				default:
					return "changed"
				}
			}
			text := shows("yaml", testAppYAML)
			testAnswer(t, "without the policy sensitive yaml is %s and environment is %s", text, shows("environment", "web:ONE=1"))
			config := providerConfig + fmt.Sprintf("resource \"routeros_app\" \"test\" {\n  disabled    = true\n  environment = [\"web:ONE=1\"]\n  yaml        = %q\n}\n", testAppYAML)
			applied := resource.TestStep{Config: config}
			switch text {
			case "hidden":
				applied.ExpectError = regexp.MustCompile(`RouterOS\s+hides\s+the\s+YAML\s+text`)
			case "shown":
				applied.Check = resource.TestCheckResourceAttr("routeros_app.test", "id", id.Value) // not replaced
			default:
				t.Fatalf("yaml is %s: the provider does not know this", text)
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config, ResourceName: "routeros_app.test", ImportState: true, ImportStateId: id.Value, ImportStatePersist: true},
					applied,
				},
			})
		})
	}
}

// appStaysOff reads the app right before the write that turns it on, and leaves it off in that write.
type appStaysOff struct {
	Client
	before func(app MikrotikItem)
}

func (c appStaysOff) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if disabled, ok := item[KeyDisabled]; ok && method == crudUpdate && !BoolFromMikrotikJSON(disabled) {
		apps, err := ReadItems(&ItemId{Name, "t068"}, "/app", c.Client)
		if err != nil || len(*apps) != 1 {
			return fmt.Errorf("the app was not read before it was turned on: %v, %w", apps, err)
		}
		c.before((*apps)[0])
		item = maps.Clone(item)
		item[KeyDisabled] = "yes"
	}
	return c.Client.SendRequest(method, url, item, result)
}

// A new app with disabled = false: the router has the environment before the write that turns the app on, and keeps it
// through that write. The app never goes on: what it would leave on a virtual router, which has no disk for apps, is not
// known.
func TestAccAppContainerEnvironmentBeforeOn(t *testing.T) {
	testRequireDeviceMode(t, "container")
	testRequireCHR(t, "it adds an app, and would turn it on")
	const environment = "web:ONE=1"
	values := map[string]cty.Value{"yaml": cty.StringVal(testAppYAML), "disabled": cty.False,
		"environment": cty.SetVal([]cty.Value{cty.StringVal(environment)})}
	testWithClients(t, func(t *testing.T, c Client) {
		check := func(when string, app MikrotikItem) {
			if app["environment"] != environment || !BoolFromMikrotikJSON(app[KeyDisabled]) {
				t.Errorf("%s the write that turns it on, the app has environment=%q disabled=%s", when, app["environment"], app[KeyDisabled])
			}
		}
		asked := 0
		r, state := ResourceApp(), &terraformsdk.InstanceState{}
		diff, err := staticTestDiff(r, state, values)
		if err != nil {
			t.Fatal(err)
		}
		diff.RawConfig = staticTestConfig(r, values)
		created, diags := r.Apply(t.Context(), state, diff, appStaysOff{c, func(app MikrotikItem) { asked++; check("before", app) }})
		if created == nil || created.ID == "" {
			t.Fatalf("no app: %v", diags)
		}
		id := &ItemId{Id, created.ID}
		t.Cleanup(func() {
			if err := DeleteItem(id, "/app", c); err != nil {
				t.Errorf("removing the app: %v", err)
			}
		})
		if asked != 1 || diags.HasError() {
			t.Fatalf("%d writes turned the app on, want 1: %v", asked, diags)
		}
		apps, err := ReadItems(id, "/app", c)
		if err != nil || len(*apps) != 1 {
			t.Fatalf("%v, %v", apps, err)
		}
		check("after", (*apps)[0])
	})
}
