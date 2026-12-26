package routeros

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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

// What RouterOS does when somebody removes a queue type that an interface uses, as a
// `terraform destroy` of both would. Nobody has measured it before this test: it takes a
// refusal for right, and otherwise fails with what the interface shows then.
func TestAccQueueInterfaceTypeInUse(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testWithClients(t, func(t *testing.T, c Client) {
		find := []string{"interface=ether2"}
		id := testAddItem(t, c, "/queue/type", MikrotikItem{"name": "t068-used", "kind": "fq-codel"})
		testRestoreItem(t, "/queue/interface", find, "queue") // Before the type goes: the clean-ups run from the last one.
		item, err := testReadItem("/queue/interface", find)
		if err != nil {
			t.Fatal(err)
		}
		url := "/queue/interface"
		if c.GetTransport() == TransportREST {
			url += "/set"
		}
		if err := c.SendRequest(crudPost, &URL{Path: url}, MikrotikItem{".id": item[".id"], "queue": "t068-used"}, nil); err != nil {
			t.Fatal(err)
		}
		refused := DeleteItem(&ItemId{Id, id}, "/queue/type", c)
		if item, err = testReadItem("/queue/interface", find); err != nil {
			t.Fatal(err)
		}
		if refused == nil {
			t.Errorf("RouterOS removed a queue type in use, and the interface shows queue=%q active-queue=%q", item["queue"], item["active-queue"])
			return
		}
		t.Logf("RouterOS refuses to remove a queue type in use: %v", refused)
		if item["queue"] != "t068-used" {
			t.Errorf("after the refusal the interface shows queue=%q", item["queue"])
		}
	})
}
