package routeros

import (
	"fmt"
	"strings"
	"testing"
)

// The line of the disk is removed: the router gets none, which is what clears it (7.25.3, hAP ax3 with a USB disk). An
// empty value is refused, and one that is left out would keep the disk. No CHR has a disk for this.
func TestAppSettingsDiskRemoved(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path = "/app/settings"
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleAppSettings})
	f.refuses["disk"] = "input does not match any value of disk"
	tf := testTerraform{t, t.TempDir()}
	for _, step := range []struct{ disk, want string }{{"usb1", "usb1"}, {"", "none"}, {"usb1-part1", "usb1-part1"}, {"none", "none"}, {"", "none"}} {
		line := ""
		if step.disk != "" {
			line = fmt.Sprintf("  disk = %q\n", step.disk)
		}
		config := "resource \"routeros_app_settings\" \"test\" {\n  router_ip = \"192.0.2.1\"\n" + line + "}\n"
		tf.run(NewProviderServer, config, "apply -auto-approve")
		if got := strings.TrimSpace(f.menus[path][0]["disk"]); got != step.want {
			t.Errorf("with disk = %q the router has %q, want %q", step.disk, got, step.want)
		}
		tf.contains(tf.run(NewProviderServer, config, "plan"), "No changes")
	}
}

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
