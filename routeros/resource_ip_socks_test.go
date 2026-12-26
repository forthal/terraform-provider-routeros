package routeros

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testRequireVirtualRouter skips a test that starts a server for others on the router: a
// real router can have clients.
func testRequireVirtualRouter(t *testing.T) {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	res, err := testReadItem("/system/resource", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !testIsCHR(res["board-name"]) {
		t.Skipf("the test starts a server, which it does only on a virtual router, and this is a %s", res["board-name"])
	}
}

// testReadAll reads all items of a menu, over a connection of its own.
func testReadAll(path string) ([]MikrotikItem, error) {
	c, close, err := testRouterClient()
	if err != nil {
		return nil, err
	}
	defer close()
	res, err := ReadItems(nil, path, c)
	if err != nil {
		return nil, err
	}
	return *res, nil
}

// testAnswer puts what a router answered into the log of the job, also when the test passes:
// the summary of testenv has nothing else of such a test than its skipped subtests, each with
// its last line. The subtest that passes is for its count: a test with none counts as skipped.
func testAnswer(t *testing.T, format string, args ...any) {
	t.Helper()
	answer := strings.Join(strings.Fields(fmt.Sprintf(format, args...)), " ") // one line
	t.Run("asked", func(*testing.T) {})
	t.Run("answer", func(t *testing.T) { t.Skip("not skipped, this is the answer: " + answer) })
}

// testSocksSettings are the settings that testRestoreItem puts back, and enabled is the first.
var testSocksSettings = []string{"enabled", "auth-method", "version", "port", "vrf"}

// testSocksEnabled reads whether the server is on.
func testSocksEnabled(want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		item, err := testReadItem("/ip/socks", nil)
		if err != nil {
			return err
		}
		if _, ok := item["enabled"]; !ok || BoolFromMikrotikJSON(item["enabled"]) != want {
			return fmt.Errorf("the SOCKS server is enabled=%q, want %v", item["enabled"], want)
		}
		return nil
	}
}

// The server runs, as the example has it: with a password, and with rules that let in one
// address of the documentation (RFC 5737), which nobody has, and refuse the rest. The rules
// and the user do not say disabled, which has to be false then. The destroy turns the server off.
func TestAccIpSocksServer(t *testing.T) {
	testRequireVirtualRouter(t)
	const (
		socks = "routeros_ip_socks.test"
		allow = "routeros_ip_socks_access.allow"
		rest  = "routeros_ip_socks_access.rest"
		user  = "routeros_ip_socks_users.test"
	)
	config := func(enabled bool, disabled string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_socks_access" "allow" {
  action      = "allow"
  src_address = "192.0.2.1"
  comment     = "t068-allow"
}

resource "routeros_ip_socks_access" "rest" {
  action     = "deny"
  comment    = "t068-rest"
  depends_on = [routeros_ip_socks_access.allow]
}

resource "routeros_ip_socks_users" "test" {
  name     = "t068-socks"
  password = "t068-Test-1"
  %[2]s
}

resource "routeros_ip_socks" "test" {
  enabled     = %[1]t
  version     = "5"
  auth_method = "password"
  depends_on  = [routeros_ip_socks_access.rest, routeros_ip_socks_users.test]
}
`, enabled, disabled)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			testRestoreItem(t, "/ip/socks", nil, testSocksSettings...)
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testCheckResourceDestroy("/ip/socks/access", "routeros_ip_socks_access"),
					testCheckResourceDestroy("/ip/socks/users", "routeros_ip_socks_users"),
					testSocksEnabled(false),
				),
				Steps: []resource.TestStep{
					{
						Config: config(true, ""),
						Check: resource.ComposeTestCheckFunc(
							testSocksEnabled(true),
							resource.TestCheckResourceAttr(socks, "enabled", "true"),
							resource.TestCheckResourceAttr(socks, "auth_method", "password"),
							resource.TestCheckResourceAttr(allow, "disabled", "false"),
							resource.TestCheckResourceAttr(allow, "src_address", "192.0.2.1"),
							resource.TestCheckResourceAttr(rest, "disabled", "false"),
							resource.TestCheckResourceAttr(rest, "action", "deny"),
							resource.TestCheckResourceAttr(user, "disabled", "false"),
							func(*terraform.State) error { // the first rule that matches decides
								items, err := testReadAll("/ip/socks/access")
								if err != nil {
									return err
								}
								if n := len(items); n < 2 || items[n-2]["comment"] != "t068-allow" || items[n-1]["comment"] != "t068-rest" {
									return fmt.Errorf("the rule that refuses the rest is not the last one, right behind the other: %v", items)
								}
								return nil
							},
						),
					},
					{
						Config: config(false, "disabled = true"),
						Check: resource.ComposeTestCheckFunc(
							testSocksEnabled(false),
							resource.TestCheckResourceAttr(user, "disabled", "true"),
						),
					},
					{ // on again, so that the destroy has something to turn off
						Config: config(true, "disabled = false"),
						Check: resource.ComposeTestCheckFunc(
							testSocksEnabled(true),
							resource.TestCheckResourceAttr(user, "disabled", "false"),
						),
					},
				},
			})
		})
	}
}

// What the manual does not say, for the log of the job (testAnswer): is version 4 taken next to a
// password, and what do the settings show when their VRF is gone? The server stays off.
func TestAccIpSocksQuestions(t *testing.T) {
	testRequireVirtualRouter(t)
	testWithClients(t, func(t *testing.T, c Client) {
		set := func(item MikrotikItem) error {
			url := "/ip/socks"
			if c.GetTransport() == TransportREST {
				url += "/set"
			}
			return c.SendRequest(crudPost, &URL{Path: url}, item, nil)
		}
		read := func() MikrotikItem {
			t.Helper()
			item, err := testReadItem("/ip/socks", nil)
			if err != nil {
				t.Fatal(err)
			}
			return item
		}
		testRestoreItem(t, "/ip/socks", nil, testSocksSettings...)
		if err := set(MikrotikItem{"enabled": "no", "version": "5", "auth-method": "password"}); err != nil {
			t.Fatal(err)
		}
		err := set(MikrotikItem{"version": "4"})
		item := read()
		testAnswer(t, "version=4 next to a password: error %v, then version=%s auth-method=%s", err, item["version"], item["auth-method"])

		bridge, err := CreateItem(t.Context(), MikrotikItem{"name": "t068-socks"}, "/interface/bridge", c)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, bridge.GetID(Id)}, "/interface/bridge", c); err != nil {
				t.Errorf("removing the bridge: %v", err)
			}
		})
		vrf, err := CreateItem(t.Context(), MikrotikItem{"name": "t068-socks-vrf", "interfaces": "t068-socks"}, "/ip/vrf", c)
		if err != nil {
			t.Fatal(err)
		}
		gone := false
		t.Cleanup(func() {
			if gone {
				return
			}
			if err := set(MikrotikItem{"vrf": "main"}); err != nil {
				t.Error(err)
			}
			if err := DeleteItem(&ItemId{Id, vrf.GetID(Id)}, "/ip/vrf", c); err != nil {
				t.Errorf("removing the VRF: %v", err)
			}
		})
		err = set(MikrotikItem{"vrf": "t068-socks-vrf"})
		testAnswer(t, "vrf that is new: error %v, then vrf=%s", err, read()["vrf"])
		err = DeleteItem(&ItemId{Id, vrf.GetID(Id)}, "/ip/vrf", c)
		gone = err == nil
		testAnswer(t, "its VRF is removed: error %v, then vrf=%s", err, read()["vrf"])
	})
}

// The destroy sends enabled=no, and nothing else: the other settings stay. A server that
// may still be on does not leave the state.
func TestDeleteSocks(t *testing.T) {
	r := ResourceIpSocks()
	for transport, path := range map[TransportType]string{TransportAPI: "/ip/socks", TransportREST: "/ip/socks/set"} {
		for _, fail := range []error{nil, errors.New("no answer")} {
			c := &staticTestClient{transport: transport, fail: fail}
			d := r.Data(&sdkterraform.InstanceState{ID: "ip.socks", Attributes: map[string]string{"enabled": "true"}})
			diags := r.DeleteContext(t.Context(), d, c)
			if want := []staticTestWrite{{crudPost, path, MikrotikItem{"enabled": "no"}}}; !reflect.DeepEqual(c.writes, want) {
				t.Errorf("%s: sent %v, want %v", path, c.writes, want)
			}
			if diags.HasError() != (fail != nil) || (d.Id() == "") != (fail == nil) {
				t.Errorf("%s, error %v: got %v, ID %q", path, fail, diags, d.Id())
			}
		}
	}
}
