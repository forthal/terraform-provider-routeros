package routeros

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	testServiceMenu   = "/interface/sstp-server/server"
	testServiceMark   = "service-off-test"
	testServiceTunnel = "10.99.72.1" // the address of the router in the tunnel
)

// testTunnel makes a tunnel of the router to its own SSTP server, which has to be on, and
// removes it after the test. RouterOS connects again by itself when the server is back.
func testTunnel(t *testing.T, rest Client) {
	t.Helper()
	const password = "only-in-this-test"
	testAdd(t, rest, "/ppp/secret", MikrotikItem{"name": testServiceMark, "password": password, "local-address": testServiceTunnel, "remote-address": "10.99.72.2"})
	testAdd(t, rest, "/interface/sstp-client", MikrotikItem{"name": testServiceMark, "connect-to": "127.0.0.1", "port": "4433", "user": testServiceMark,
		"password": password, "disabled": "no"})
	waitTunnel(t, rest, true)
}

// testAdd adds an item for the time of the test.
func testAdd(t *testing.T, rest Client, path string, item MikrotikItem) {
	t.Helper()
	added, err := CreateItem(t.Context(), item, path, rest)
	if err != nil {
		t.Fatal(path, err)
	}
	t.Cleanup(func() {
		if err := DeleteItem(&ItemId{Id, added.GetID(Id)}, path, rest); err != nil {
			t.Errorf("removing what the test added to %s: %v", path, err)
		}
	})
}

// waitTunnel waits until the router has the address of the tunnel, or has it no more.
func waitTunnel(t *testing.T, rest Client, want bool) {
	t.Helper()
	for start := time.Now(); ; time.Sleep(200 * time.Millisecond) {
		items, err := ReadItems(nil, "/ip/address", rest)
		if err != nil {
			t.Fatal(err)
		}
		up := false
		for _, item := range *items {
			up = up || strings.HasPrefix(item["address"], testServiceTunnel+"/")
		}
		if up == want {
			return
		}
		if time.Since(start) > time.Minute {
			t.Fatalf("the tunnel is up: %v, want %v", up, want)
		}
	}
}

// A removed enabled = true turns a service off, with safe_mode on (ADR-0006). That is undone when the
// provider reaches the router through the service, and stays when only others use it.
func TestAccServiceOffSafeMode(t *testing.T) {
	config := func(line string) string {
		return providerConfig + fmt.Sprintf("\nresource \"routeros_interface_sstp_server\" \"test\" {\n  port = 4433\n  %s\n}\n", line)
	}
	const on = "enabled = true"
	for name, through := range map[string]bool{"the provider uses it": true, "others use it": false} {
		t.Run(name, func(t *testing.T) {
			testRestoreItem(t, testServiceMenu, nil, "enabled", "port")
			rest, safe := testSafeModeRouter(t)
			t.Setenv("ROS_SAFE_MODE_TIMEOUT", "30")
			var clients []any // of the provider, one for each command of Terraform
			configure := testAccProvider.ConfigureContextFunc
			t.Cleanup(func() { testAccProvider.ConfigureContextFunc = configure })
			testAccProvider.ConfigureContextFunc = func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
				c, diags := configure(ctx, d)
				clients = append(clients, c)
				return c, diags
			}
			// inSafeMode tells whether one of them has made a write in Safe Mode, and has confirmed it.
			inSafeMode := func() bool {
				return slices.ContainsFunc(clients, func(c any) bool {
					safe, ok := c.(*safeModeClient)
					return ok && !safe.spareSince.IsZero()
				})
			}
			runs := func(want bool) resource.TestCheckFunc {
				return func(*terraform.State) error {
					items, err := ReadItems(nil, testServiceMenu, rest)
					if err != nil {
						return err
					}
					if got := BoolFromMikrotikJSON((*items)[0]["enabled"]); got != want {
						return fmt.Errorf("the service is on: %v, want %v", got, want)
					}
					return nil
				}
			}
			empty := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
			steps := []resource.TestStep{{Config: config(on), Check: runs(true)}}
			setup := func() {
				testTunnel(t, rest)
				if through {
					// What comes to the API from outside goes to the address that only the tunnel has.
					testAdd(t, rest, "/ip/firewall/nat", MikrotikItem{"chain": "dstnat", "action": "dst-nat", "protocol": "tcp", "dst-port": "8728,8729",
						"in-interface": "ether1", "to-addresses": testServiceTunnel, "comment": testServiceMark})
				}
			}
			if through {
				steps = append(steps,
					resource.TestStep{PreConfig: setup, Config: config(""), ExpectError: regexp.MustCompile(`(?s)Safe\s+Mode:.*the\s+router\s+undid\s+it`)},
					// On again, also in the state.
					resource.TestStep{PreConfig: func() { waitTunnel(t, rest, true) }, Config: config(on), Check: runs(true), ConfigPlanChecks: empty})
			} else {
				steps = append(steps,
					resource.TestStep{PreConfig: func() { setup(); clients = nil }, Config: config(""), Check: func(s *terraform.State) error {
						if !inSafeMode() {
							return errors.New("the service went off without Safe Mode")
						}
						return runs(false)(s)
					}},
					resource.TestStep{PreConfig: func() { waitTunnel(t, rest, false) }, Config: config(""), Check: runs(false), ConfigPlanChecks: empty})
			}
			resource.Test(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: steps})
			checkSafeModeFree(t, safe())
		})
	}
}

// Every service of the CI router goes off on each transport, and stays on when only the router has it on.
func TestAccServicesOff(t *testing.T) {
	const openVPN = "routeros_ovpn_server"
	arguments := map[string]string{openVPN: `name = "service-off"`, "routeros_interface_sstp_server": "port = 4433", "routeros_ip_proxy": "port = [8080]", "routeros_ip_socks": "port = 1080",
		// Nothing answers there: a server takes over the router.
		"routeros_tr069_client": `acs_url = "http://127.0.0.1:9/service-off"
  connection_request_username = "service-off"
  connection_request_password = "service-Off-1"`}
	for resourceName, r := range servicesOf(t) {
		for _, name := range testNames {
			t.Run(resourceName+"/"+name, func(t *testing.T) {
				path := r.Schema[MetaResourcePath].Default.(string)
				config := func(line string) string {
					return fmt.Sprintf("%s\nresource %q \"test\" {\n  %s\n  %s\n}\n", providerConfig, resourceName, arguments[resourceName], line)
				}
				var find []string
				if resourceName == openVPN {
					find = []string{"name=service-off"}
				}
				runs := func(want bool) resource.TestCheckFunc {
					return func(*terraform.State) error {
						item, err := testReadItem(path, find)
						if disabled, ok := item["disabled"]; ok && resourceName == openVPN {
							item["enabled"] = BoolToMikrotikJSON(!BoolFromMikrotikJSON(disabled))
						}
						if err == nil && BoolFromMikrotikJSON(item["enabled"]) != want {
							err = fmt.Errorf("enabled on the router is %q, want %v", item["enabled"], want)
						}
						return err
					}
				}
				empty := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
						testServicePackage(t, path)
						if resourceName == openVPN {
							testOwnOvpnServer(t, "service-off")
						} else {
							testRestoreItem(t, path, nil, "enabled", "port", "acs-url", "connection-request-username", "connection-request-password")
						}
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					Steps: []resource.TestStep{
						{Config: config("enabled = true"), Check: runs(true)},
						{Config: config(""), Check: runs(false), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction(resourceName+".test", plancheck.ResourceActionUpdate)}}},
						{Config: config(""), Check: runs(false), ConfigPlanChecks: empty},
					},
				})
			})
		}
	}
}

// A new entry of the OpenVPN server is off until somebody turns it on, so a removed enabled = true can turn it off, too.
func TestAccNewOpenVPNServerIsOff(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testAccPreCheck(t)
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient) // After the cleanup of testAdd, which needs the client.
	const path = "/interface/ovpn-server/server"
	for name, item := range map[string]MikrotikItem{
		"only a name":        {"name": "service-off-a"},
		"with other values":  {"name": "service-off-b", "port": "11940", "protocol": "udp", "mode": "ethernet"},
		"with a certificate": {"name": "service-off-c", "port": "11941", "require-client-certificate": "yes"},
	} {
		testAdd(t, c, path, item)
		found, err := testReadItem(path, []string{"name=" + item["name"]})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: disabled = %q", name, found["disabled"])
		if found["disabled"] != "true" {
			t.Errorf("%s: a new server has disabled = %q, want true", name, found["disabled"])
		}
	}
}

// testServicePackage skips the test on a router without the package of a service.
func testServicePackage(t *testing.T, path string) {
	t.Helper()
	pkg := map[string]string{"/file/rsync-daemon": "rose-storage", "/tr069-client": "tr069-client"}[path]
	if pkg == "" {
		return
	}
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	(&lifecycleRun{lifecycle: lifecycle{needs: needs{pkg: pkg}}}).require(t, c)
}

// A new router has these services off, so a removed enabled = true can turn them off, too. The tests that turn one on put
// back what was there.
func TestAccNewServicesAreOff(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testAccPreCheck(t)
	testRequireTestRouter(t)
	for _, path := range []string{"/file/rsync-daemon", "/interface/pptp-server/server", "/tr069-client"} {
		t.Run(path, func(t *testing.T) {
			testServicePackage(t, path)
			found, err := testReadItem(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			enabled, ok := found["enabled"]
			t.Logf("enabled = %q", enabled)
			if !ok || BoolFromMikrotikJSON(enabled) {
				t.Errorf("enabled = %q, want it off", enabled)
			}
		})
	}
}
