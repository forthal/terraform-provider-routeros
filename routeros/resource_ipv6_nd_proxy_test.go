package routeros

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The interface of a proxy is removed while the proxy names it, as somebody can do on the
// router. RouterOS does not remove a proxy that never had an interface, so this one has to
// go in the same way as any other: a destroy sends the same.
func TestAccIpv6NdProxyWithoutItsInterface(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	const path, address = "/ipv6/nd/proxy", "2001:db8::68"
	testWithClients(t, func(t *testing.T, c Client) {
		testAddItem(t, c, "/interface/bridge", MikrotikItem{"name": "t068-other"})
		bridge, err := CreateItem(t.Context(), MikrotikItem{"name": "t068-gone"}, "/interface/bridge", c)
		if err != nil {
			t.Fatal(err)
		}
		bridgeID, gone := &ItemId{Id, bridge.GetID(Id)}, false
		t.Cleanup(func() {
			if gone {
				return
			}
			if err := DeleteItem(bridgeID, "/interface/bridge", c); err != nil {
				t.Errorf("removing the bridge: %v", err)
			}
		})
		proxy, err := CreateItem(t.Context(), MikrotikItem{"address": address, "interface": "t068-gone", "disabled": "yes"}, path, c)
		if err != nil {
			t.Fatal(err)
		}
		id, removed := &ItemId{Id, proxy.GetID(Id)}, false
		t.Cleanup(func() {
			if removed {
				return
			}
			// With an interface that exists, RouterOS removes it.
			if _, err := UpdateItem(id, path, MikrotikItem{"interface": "t068-other"}, c); err != nil {
				t.Errorf("giving the proxy another interface: %v", err)
			}
			if err := DeleteItem(id, path, c); err != nil {
				t.Errorf("removing the proxy with another interface: %v", err)
			}
		})

		err = DeleteItem(bridgeID, "/interface/bridge", c)
		gone = err == nil
		items, readErr := ReadItems(id, path, c)
		if readErr != nil {
			t.Fatal(readErr)
		}
		shown := "nothing, the proxy is gone, too"
		if removed = len(*items) == 0; !removed {
			shown = fmt.Sprintf("interface=%q", (*items)[0]["interface"])
		}
		t.Run("remove", func(t *testing.T) {
			if removed {
				return
			}
			if err := DeleteItem(id, path, c); err != nil {
				t.Fatalf("the proxy shows %s after its interface is gone, and RouterOS does not remove it: %v", shown, err)
			}
			removed = true
		})
		testAnswer(t, "the interface of a proxy is removed: error %v, then it shows %s", err, shown)
	})
}
