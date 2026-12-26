package routeros

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The interface of a proxy is removed while the proxy names it, as somebody can do on the
// router. RouterOS does not remove the proxy then, and a destroy does all the same (deleteNdProxy).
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
			err := DeleteItem(id, path, c)
			if removed = err == nil; removed {
				t.Fatalf("RouterOS removes a proxy by now that shows %s, so deleteNdProxy is not needed any more", shown)
			}
			t.Logf("the proxy shows %s, and RouterOS does not remove it: %v", shown, err)
			d := ResourceIpv6NdProxy().TestResourceData()
			d.SetId(id.Value)
			if diags := ResourceIpv6NdProxy().DeleteContext(t.Context(), d, c); diags.HasError() {
				t.Fatalf("a destroy does not remove the proxy: %v", diags)
			}
			items, err := ReadItems(id, path, c)
			if err != nil && !errors.Is(err, errorNoLongerExists) {
				t.Fatal(err)
			}
			if len(*items) > 0 {
				t.Fatalf("the proxy is still there after a destroy: %v", *items)
			}
			removed = true
		})
		testAnswer(t, "the interface of a proxy is removed: error %v, then it shows %s", err, shown)

		// Turned off, as deleteNdProxy has it.
		item, err := CreateItem(t.Context(), MikrotikItem{"address": "2001:db8::69", "interface": ndProxyOther, "disabled": "yes"}, path, c)
		if err == nil {
			err = DeleteItem(&ItemId{Id, item.GetID(Id)}, path, c)
		}
		testAnswer(t, "a proxy on %s is added and removed: error %v", ndProxyOther, err)
	})
}

// A replacement and a destroy by Terraform, each after somebody has removed the interface of the
// proxy; also with safe_mode, where each write has its own check.
func TestAccIpv6NdProxyReplaced(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	const path, address = "/ipv6/nd/proxy", "routeros_ipv6_nd_proxy.test"
	config := func(name string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ipv6_nd_proxy" "test" {
  address   = "2001:db8::70"
  interface = %q
  disabled  = true
}
`, name)
	}
	for _, name := range append([]string{"API with safe_mode"}, testNames...) {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			if name == "API with safe_mode" {
				t.Setenv("ROS_SAFE_MODE", "true")
			}
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			bridges := map[string]*ItemId{}
			add := func(name string) {
				bridge, err := CreateItem(t.Context(), MikrotikItem{"name": name}, "/interface/bridge", c)
				if err != nil {
					t.Fatal(err)
				}
				bridges[name] = &ItemId{Id, bridge.GetID(Id)}
			}
			remove := func(name string) func() {
				return func() {
					if err := DeleteItem(bridges[name], "/interface/bridge", c); err != nil {
						t.Fatal(err)
					}
					delete(bridges, name)
				}
			}
			t.Cleanup(func() {
				for name, id := range bridges {
					if err := DeleteItem(id, "/interface/bridge", c); err != nil {
						t.Errorf("removing the bridge %s: %v", name, err)
					}
				}
			})
			add("t068-a")
			add("t068-b")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_ipv6_nd_proxy"),
				Steps: []resource.TestStep{
					{Config: config("t068-a")},
					{
						PreConfig: remove("t068-a"), Config: config("t068-b"), Taint: []string{address},
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace)}},
						Check: func(*terraform.State) error {
							items, err := testReadAll(path)
							if err != nil {
								return err
							}
							on := []string{}
							for _, item := range items {
								if item["address"] == "2001:db8::70" {
									on = append(on, item["interface"])
								}
							}
							if len(on) != 1 || on[0] != "t068-b" {
								return fmt.Errorf("the proxies for the address are on %q, want one on t068-b", on)
							}
							return nil
						},
					},
					{PreConfig: remove("t068-b"), Config: config("t068-b"), Destroy: true},
				},
			})
		})
	}
}
