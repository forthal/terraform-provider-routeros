package routeros

import "testing"

// The bridge that the settings name is removed: RouterOS does that, and shows its number then. The
// description of lan_bridge says so.
func TestAccAppSettingsBridgeInUse(t *testing.T) {
	testRequireCHR(t, "it changes the bridge of the apps")
	const path = "/app/settings"
	testWithClients(t, func(t *testing.T, c Client) {
		bridge, err := CreateItem(t.Context(), MikrotikItem{"name": "t068-used"}, "/interface/bridge", c)
		if err != nil {
			t.Fatal(err)
		}
		id, removed := &ItemId{Id, bridge.GetID(Id)}, false
		t.Cleanup(func() {
			if !removed {
				if err := DeleteItem(id, "/interface/bridge", c); err != nil {
					t.Errorf("removing the bridge: %v", err)
				}
			}
		})
		testRestoreItem(t, path, nil, "!lan-bridge")
		shows := func() string {
			t.Helper()
			item, err := testReadItem(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			return item["lan-bridge"]
		}
		if err := testSet(path, MikrotikItem{"lan-bridge": "t068-used"}); err != nil {
			t.Fatal(err)
		}
		if got := shows(); got != "t068-used" {
			t.Fatalf("lan-bridge is %q", got)
		}
		if err := DeleteItem(id, "/interface/bridge", c); err != nil {
			t.Fatalf("RouterOS keeps a bridge in use now: %v", err)
		}
		removed = true
		if got := shows(); got != id.Value {
			t.Errorf("without the bridge %s lan-bridge is %q", id.Value, got)
		}
	})
}
