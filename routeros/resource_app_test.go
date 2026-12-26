package routeros

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
// same write, and so does an empty value (7.24.8, 7.25.3 and 7.26rc4). So the provider writes it on its own after both.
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

// An environment that somebody gave the app on the router stays when Terraform changes the YAML text, and one
// from the configuration goes when its line is removed.
func TestAccAppContainerEnvironmentStays(t *testing.T) {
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
	has := func(want string) resource.TestCheckFunc {
		return testCheckRouterItemAttr(app, "/app", "environment", want)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/app", "routeros_app"),
				Steps: []resource.TestStep{
					{Config: config("One", ""), Check: has("")},
					{PreConfig: func() { byHand(t) }, Config: config("Two", ""), Check: has("web:ONE=1")},
					{Config: config("Three", "  environment = [\"web:TWO=2\"]\n"), Check: has("web:TWO=2")},
					{Config: config("Three", ""), Check: has("")},
				},
			})
		})
	}
}

// appStaysOff reads the app right before the write that turns it on, and leaves it off in that write.
type appStaysOff struct {
	Client
	id     *ItemId
	before func(app MikrotikItem)
}

func (c appStaysOff) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if disabled, ok := item[KeyDisabled]; ok && method == crudUpdate && !BoolFromMikrotikJSON(disabled) {
		apps, err := ReadItems(c.id, "/app", c.Client)
		if err != nil || len(*apps) != 1 {
			return fmt.Errorf("the app was not read before it was turned on: %v, %w", apps, err)
		}
		c.before((*apps)[0])
		item = maps.Clone(item)
		item[KeyDisabled] = "yes"
	}
	return c.Client.SendRequest(method, url, item, result)
}

// A new YAML text and disabled = false in one apply: the router has the environment before the write that turns the app
// on, also one that only the router has, and keeps it through that write. The app never goes on: what it would leave on a
// virtual router, which has no disk for apps, is not known.
func TestAccAppContainerEnvironmentBeforeOn(t *testing.T) {
	testRequireDeviceMode(t, "container")
	testRequireCHR(t, "it adds an app, and changes its YAML text")
	const one, two = "web:ONE=1", "web:TWO=2"
	other := strings.Replace(testAppYAML, "descr: One", "descr: Two", 1)
	for name, configured := range map[string]bool{"of the configuration": true, "by hand": false} {
		t.Run(name, func(t *testing.T) {
			testWithClients(t, func(t *testing.T, c Client) {
				id := &ItemId{Id, testAddItem(t, c, "/app", MikrotikItem{"disabled": "yes", "yaml": testAppYAML})}
				if _, err := UpdateItem(id, "/app", MikrotikItem{"environment": one}, c); err != nil {
					t.Fatal(err)
				}
				want := one
				values := map[string]cty.Value{"yaml": cty.StringVal(other), "disabled": cty.False}
				if configured {
					want = two
					values["environment"] = cty.SetVal([]cty.Value{cty.StringVal(two)})
				}
				check := func(when string, app MikrotikItem) {
					if app["environment"] != want || !BoolFromMikrotikJSON(app[KeyDisabled]) || !strings.Contains(app["yaml"], "Two") {
						t.Errorf("%s the write that turns it on, the app has environment=%q disabled=%s and the new text: %v, want environment=%q",
							when, app["environment"], app[KeyDisabled], strings.Contains(app["yaml"], "Two"), want)
					}
				}
				asked := 0
				off := appStaysOff{c, id, func(app MikrotikItem) { asked++; check("before", app) }}
				_, diags := testApplyWith(t, ResourceApp(), map[string]string{"id": id.Value, "yaml": testAppYAML, "disabled": "true"}, values, off)
				if asked != 1 || diags.HasError() {
					t.Fatalf("%d writes turned the app on, want 1: %v", asked, diags)
				}
				apps, err := ReadItems(id, "/app", c)
				if err != nil || len(*apps) != 1 {
					t.Fatalf("%v, %v", apps, err)
				}
				check("after", (*apps)[0])
			})
		})
	}
}
