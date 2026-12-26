package routeros

import (
	"maps"
	"testing"
)

// The common test takes an item that the router makes: the one of its values, writes what
// that item shows as its own default, and puts back what was there before.
func TestClearFieldsOfPickedItem(t *testing.T) {
	const path = "/queue/interface"
	items := []MikrotikItem{
		{".id": "*1", "interface": "ether1", "queue": "only-hardware-queue", "default-queue": "only-hardware-queue"},
		{".id": "*2", "interface": "wifi1", "queue": "ethernet-default", "default-queue": "wireless-default"},
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: path}})
	for _, item := range items {
		f.menus[path] = append(f.menus[path], maps.Clone(item))
	}
	wrote := map[string]bool{}
	f.broken = func(_, _ string, sent MikrotikItem) bool {
		wrote[sent["queue"]] = true
		return false
	}
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	menu := clearedMenu{path: path, pick: MikrotikItem{"interface": "wifi1"}, fields: "queue=default-small | as default-queue"}
	if !t.Run("wifi1", func(t *testing.T) { testClearMenu(t, c, menu) }) {
		return
	}
	for _, v := range []string{"default-small", "wireless-default"} {
		if !wrote[v] {
			t.Errorf("the test did not write %s", v)
		}
	}
	for i, item := range items {
		if got := f.menus[path][i]; !maps.Equal(got, item) {
			t.Errorf("after the test the router has %v, want %v", got, item)
		}
	}

	menu.pick = MikrotikItem{"interface": "ether9"}
	t.Run("not there", func(t *testing.T) {
		defer func() {
			if !t.Skipped() {
				t.Error("no skip, and the router has no such item")
			}
		}()
		testClearMenu(t, c, menu)
	})
}
