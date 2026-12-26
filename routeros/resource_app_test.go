package routeros

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// testAppYAML is an app whose image nobody has: it is at an address of the documentation (RFC 5737).
const testAppYAML = "name: t068\ndescr: One\nservices:\n  web:\n    image: 192.0.2.1/t068:1\n"

// An app that is removed and then created again under the same name: the next plan is empty, as
// after the first time. It is off all along, so it has no data: TestAccAppContainerTurnedOn asks
// about one that was on.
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

// testAppLeft counts what an app can leave on the router.
func testAppLeft(t *testing.T, c Client) string {
	t.Helper()
	var out []string
	for _, path := range []string{"/app", "/container", "/interface/veth", "/ip/firewall/nat", "/ip/firewall/mangle", "/ip/address", "/file"} {
		items, err := ReadItems(nil, path, c)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		n, names := 0, []string{}
		for _, item := range *items {
			switch {
			case path == "/app" && item["custom"] != "true": // the catalog
			case path == "/file" && !strings.Contains(item["name"], "apps"):
			default:
				n++
				if path == "/file" {
					names = append(names, item["name"])
				}
			}
		}
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %d %s", path, n, strings.Join(names, " "))))
	}
	return strings.Join(out, ", ")
}

// An app that is on, which nobody has measured: whether RouterOS removes it right after it was
// turned off, as deleteApp does, what is left, and whether it can be created again under the
// same name. The disk is in the memory of the router, and the image never comes, so this says
// nothing about an app that has run.
func TestAccAppContainerTurnedOn(t *testing.T) {
	testRequireDeviceMode(t, "container")
	testRequireCHR(t, "an app that is on writes to the disk, and adds a bridge and firewall rules")
	s := ResourceApp().Schema
	testWithClients(t, func(t *testing.T, c Client) {
		disk, err := CreateItem(t.Context(), MikrotikItem{"type": "tmpfs", "tmpfs-max-size": "67108864", "slot": "t068"}, "/disk", c)
		if err != nil {
			testAnswer(t, "no disk in the memory: %v", err)
			return
		}
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, disk.GetID(Id)}, "/disk", c); err != nil {
				t.Errorf("removing the disk: %v", err)
			}
		})
		testRestoreItem(t, "/app/settings", nil, "disk", "!router-ip")
		url := "/app/settings"
		if c.GetTransport() == TransportREST {
			url += "/set"
		}
		if err := c.SendRequest(crudPost, &URL{Path: url}, MikrotikItem{"disk": "t068", "router-ip": "192.0.2.1"}, nil); err != nil {
			testAnswer(t, "the settings take no disk in the memory: %v", err)
			return
		}
		before := testAppLeft(t, c)
		for _, name := range []string{"first", "created again"} {
			t.Run(name, func(t *testing.T) {
				res, err := CreateItem(t.Context(), MikrotikItem{"yaml": testAppYAML, "disabled": "yes", "network": "internal", "use-https": "no"}, "/app", c)
				if err != nil {
					testAnswer(t, "not created: %v", err)
					return
				}
				id := &ItemId{Id, res.GetID(Id)}
				_, onErr := UpdateItem(id, "/app", MikrotikItem{"disabled": "no"}, c)
				var seen []string
				for range 15 {
					items, err := ReadItems(id, "/app", c)
					if err != nil || len(*items) != 1 {
						seen = append(seen, fmt.Sprintf("it cannot be read: %v", err))
						break
					}
					app := (*items)[0]
					state := fmt.Sprintf("disabled=%s running=%s status=%q", app["disabled"], app["running"], app["status"])
					if len(seen) == 0 || seen[len(seen)-1] != state {
						seen = append(seen, state)
					}
					time.Sleep(time.Second)
				}
				on := testAppLeft(t, c)

				start, tries := time.Now(), 0
				var refused string
				for ; ; time.Sleep(2 * time.Second) {
					d := ResourceApp().TestResourceData()
					d.SetId(id.Value)
					tries++
					diags := deleteApp(s)(t.Context(), d, c)
					if !diags.HasError() {
						break
					}
					refused = diags[0].Summary + " " + diags[0].Detail
					if time.Since(start) > time.Minute {
						t.Errorf("the app is still there after a minute: %s", refused)
						break
					}
				}
				testAnswer(t, "turned on: %v; then %s; with it %s; removed at try %d after %s (refused: %q); left %s; before %s",
					onErr, strings.Join(seen, ", then "), on, tries, time.Since(start).Round(time.Second), refused, testAppLeft(t, c), before)
			})
		}
	})
}
