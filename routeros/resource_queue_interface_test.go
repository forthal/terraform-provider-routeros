package routeros

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const testQueueInterface = "routeros_queue_interface.test"

// A queue type of one's own on an interface, and the way to be rid of both that the
// documentation of queue has: first back to default_queue, then without the type. After
// the destroy the interface still has the queue, so another order leaves the type in use.
func TestAccQueueInterfaceOwnType(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	find := []string{"interface=ether2"}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			item, err := testReadItem("/queue/interface", find)
			if err != nil {
				t.Fatal(err)
			}
			byDefault := item["default-queue"]
			if byDefault == "" {
				t.Fatalf("ether2 shows no default-queue: %v", item)
			}
			const ownType = `
resource "routeros_queue_type" "test" {
  name = "t068-own"
  kind = "fq-codel"
}
`
			config := func(types, queue string) string {
				return providerConfig + types + fmt.Sprintf(`
resource "routeros_queue_interface" "test" {
  interface = "ether2"
  queue     = %s
}
`, queue)
			}
			testRestoreItem(t, "/queue/interface", find, "queue")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps: []resource.TestStep{
					{
						Config: config(ownType, "routeros_queue_type.test.name"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testQueueInterface, "queue", "t068-own"),
							resource.TestCheckResourceAttr(testQueueInterface, "default_queue", byDefault),
						),
					},
					{
						Config: config(ownType, fmt.Sprintf("%q", byDefault)),
						Check:  resource.TestCheckResourceAttr(testQueueInterface, "queue", byDefault),
					},
					{
						Config: config("", fmt.Sprintf("%q", byDefault)),
						Check:  resource.TestCheckResourceAttr(testQueueInterface, "queue", byDefault),
					},
				},
			})
		})
	}
}

// RouterOS deletes a queue type that an interface uses, and the interface then shows the
// number of the type that is gone. The description of queue says so: this fails when a
// release does something else.
func TestAccQueueInterfaceTypeInUse(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testWithClients(t, func(t *testing.T, c Client) {
		find := []string{"interface=ether2"}
		const name = "t068-used"
		res, err := CreateItem(t.Context(), MikrotikItem{"name": name, "kind": "fq-codel"}, "/queue/type", c)
		if err != nil {
			t.Fatal(err)
		}
		id := res.GetID(Id)
		t.Cleanup(func() { // The type is only there when the test has failed.
			if items, err := ReadItems(&ItemId{Name, name}, "/queue/type", c); err != nil {
				t.Errorf("looking for queue type %s: %v", name, err)
			} else if len(*items) > 0 {
				if err := DeleteItem(&ItemId{Id, id}, "/queue/type", c); err != nil {
					t.Errorf("removing queue type %s: %v", id, err)
				}
			}
		})
		testRestoreItem(t, "/queue/interface", find, "queue") // Before the type goes: the clean-ups run from the last one.
		item, err := testReadItem("/queue/interface", find)
		if err != nil {
			t.Fatal(err)
		}
		url := "/queue/interface"
		if c.GetTransport() == TransportREST {
			url += "/set"
		}
		if err := c.SendRequest(crudPost, &URL{Path: url}, MikrotikItem{".id": item[".id"], "queue": name}, nil); err != nil {
			t.Fatal(err)
		}
		if err := DeleteItem(&ItemId{Id, id}, "/queue/type", c); err != nil {
			t.Fatalf("RouterOS does not delete a queue type in use any more: %v", err)
		}
		if item, err = testReadItem("/queue/interface", find); err != nil {
			t.Fatal(err)
		}
		if item["queue"] != id {
			t.Errorf("the interface shows queue=%q, and not %s, the number of the queue type that is gone", item["queue"], id)
		}
	})
}

// queueTypeReplaced are the steps of a queue type that is replaced by one of the same name while an interface uses it, as
// with terraform apply -replace. Nothing in the configuration changes for the interface, so this apply leaves it with the
// number of the type that is gone. The next plan shows it, and that apply puts it right.
func queueTypeReplaced(byDefault string) []resource.TestStep {
	const queueType = `
resource "routeros_queue_type" "test" {
  name = "t068-replaced"
  kind = "fq-codel"
}
`
	with := func(queue string) string {
		return providerConfig + queueType + fmt.Sprintf(`
resource "routeros_queue_interface" "test" {
  interface = "ether2"
  queue     = %s
}
`, queue)
	}
	used := with("routeros_queue_type.test.name")
	return []resource.TestStep{
		{Config: used, Check: resource.TestCheckResourceAttr(testQueueInterface, "queue", "t068-replaced")},
		{Config: used, Taint: []string{"routeros_queue_type.test"}, ExpectNonEmptyPlan: true},
		{
			Config: used,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction("routeros_queue_type.test", plancheck.ResourceActionNoop),
				plancheck.ExpectResourceAction(testQueueInterface, plancheck.ResourceActionUpdate),
			}},
			Check: resource.TestCheckResourceAttr(testQueueInterface, "queue", "t068-replaced"),
		},
		{Config: with(fmt.Sprintf("%q", byDefault))}, // Before the type goes.
	}
}

func TestAccQueueInterfaceTypeReplaced(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	find := []string{"interface=ether2"}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			item, err := testReadItem("/queue/interface", find)
			if err != nil {
				t.Fatal(err)
			}
			if item["default-queue"] == "" {
				t.Fatalf("ether2 shows no default-queue: %v", item)
			}
			testRestoreItem(t, "/queue/interface", find, "queue")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps:                    queueTypeReplaced(item["default-queue"]),
			})
		})
	}
}

// The same on a router that deletes a queue type in use as RouterOS does (TestAccQueueInterfaceTypeInUse).
func TestQueueInterfaceTypeReplaced(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: "/queue/interface"}})
	f.settings["/queue/interface"] = true
	f.keys["/queue/interface"] = "interface"
	used := MikrotikItem{".id": "*A", "interface": "ether2", "queue": "default", "default-queue": "default"}
	f.menus["/queue/interface"] = []MikrotikItem{used}
	f.broken = func(method, path string, _ MikrotikItem) bool {
		if id, ok := strings.CutPrefix(path, "/queue/type/"); ok && method == http.MethodDelete {
			used["queue"] = id
		}
		return false
	}
	testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: queueTypeReplaced("default")})
}
