package routeros

import (
	"fmt"
	"strings"
	"testing"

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

// What RouterOS does with the environment of an app. The provider writes it after the add, and again
// after a new YAML text; nobody has measured what clears it, so the plan refuses that.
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
