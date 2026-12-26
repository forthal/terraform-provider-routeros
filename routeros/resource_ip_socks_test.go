package routeros

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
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

// A password with version 4 is refused in the plan, also when 4 is only what the router has or gets
// without a version in the configuration. The server stays off.
func TestAccIpSocksPasswordVersion(t *testing.T) {
	testRequireVirtualRouter(t)
	config := func(args string) string {
		return providerConfig + "resource \"routeros_ip_socks\" \"test\" {\n  enabled = false\n" + args + "\n}\n"
	}
	const password, version = "  auth_method = \"password\"\n", "  version = \"5\"\n"
	refused := regexp.MustCompile(`needs\s+version\s+=\s+"5"`)
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			testRestoreItem(t, "/ip/socks", nil, testSocksSettings...)
			set := func(version string) func() {
				return func() {
					c, close, err := testRouterClient()
					if err != nil {
						t.Fatal(err)
					}
					defer close()
					url := "/ip/socks"
					if c.GetTransport() == TransportREST {
						url += "/set"
					}
					if err := c.SendRequest(crudPost, &URL{Path: url}, MikrotikItem{"enabled": "no", "auth-method": "none", "version": version}, nil); err != nil {
						t.Fatal(err)
					}
				}
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{PreConfig: set("4"), Config: config(password), ExpectError: refused},
					{Config: config(password + "  version = \"4\"\n"), ExpectError: refused},
					{PreConfig: set("5"), Config: config(password)}, // the version of the router, which stays
					{Config: config(password + version)},
					{Config: config(password), ExpectError: refused}, // the removal would give the server version 4
					{Config: config(password + version)},
					{Config: config("")}, // and no password either
				},
			})
		})
	}
}

// What the configuration does not have is the default after a removal, and otherwise the value of the router.
func TestSocksPasswordVersion(t *testing.T) {
	staticTestSetVersion(t)
	null, unknown, password, none := cty.NullVal(cty.String), cty.UnknownVal(cty.String), cty.StringVal("password"), cty.StringVal("none")
	four, five := cty.StringVal("4"), cty.StringVal("5")
	for name, tt := range map[string]struct {
		state         map[string]string // nil before a create
		auth, version cty.Value
		router        MikrotikItem // nil: it is not asked
		fail          error
		want          string // in the error
	}{
		"version 5":                        {auth: password, version: five},
		"version 4":                        {auth: password, version: four, want: `needs version = "5"`},
		"version 4 without a password":     {auth: none, version: four},
		"not known yet":                    {auth: password, version: unknown},
		"the password is not known yet":    {auth: unknown, version: four},
		"neither, whatever the router has": {auth: null, version: null},
		"the router has 4":                 {auth: password, version: null, router: MikrotikItem{"version": "4"}, want: "no version, and the router has 4"},
		"the router has 5":                 {auth: password, version: null, router: MikrotikItem{"version": "5"}},
		"the router does not answer":       {auth: password, version: null, router: MikrotikItem{}, fail: errors.New("no answer"), want: "no answer"},
		"the router has a password":        {auth: null, version: four, router: MikrotikItem{"auth-method": "password"}, want: "no auth_method, and the router has password"},
		"the router has no password":       {auth: null, version: four, router: MikrotikItem{"auth-method": "none"}},
		"the version is removed": {state: map[string]string{"auth_method": "password", "version": "5"}, auth: password, version: null,
			want: "the router gets its default, 4"},
		"the password is removed":       {state: map[string]string{"auth_method": "password", "version": "5"}, auth: null, version: four},
		"the version was never there":   {state: map[string]string{"auth_method": "password"}, auth: password, version: null, router: MikrotikItem{"version": "4"}, want: "the router has 4"},
		"the password comes, 4 is left": {state: map[string]string{"version": "4"}, auth: password, version: four, want: `needs version = "5"`},
	} {
		t.Run(name, func(t *testing.T) {
			r := ResourceIpSocks()
			asked := false
			var c Client = &socksTestClient{item: tt.router, fail: tt.fail, asked: &asked}
			state := &sdkterraform.InstanceState{}
			if tt.state != nil {
				state = &sdkterraform.InstanceState{ID: "ip.socks", Attributes: tt.state}
			}
			config := staticTestConfig(r, map[string]cty.Value{"auth_method": tt.auth, "version": tt.version})
			state.RawConfig = config
			_, err := r.SimpleDiff(t.Context(), state, sdkterraform.NewResourceConfigShimmed(config, r.CoreConfigSchema()), c)
			if (err != nil) != (tt.want != "") || err != nil && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if asked != (tt.router != nil) {
				t.Errorf("the router was asked: %v", asked)
			}
		})
	}
	// Without a client, as before the provider is configured, only the configuration counts.
	r := ResourceIpSocks()
	config := staticTestConfig(r, map[string]cty.Value{"auth_method": password})
	if _, err := r.SimpleDiff(t.Context(), &sdkterraform.InstanceState{RawConfig: config}, sdkterraform.NewResourceConfigShimmed(config, r.CoreConfigSchema()), nil); err != nil {
		t.Error(err)
	}
}

// socksTestClient has the settings of the server, and takes nothing.
type socksTestClient struct {
	item  MikrotikItem
	fail  error
	asked *bool
}

func (c *socksTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *socksTestClient) GetTransport() TransportType  { return TransportAPI }
func (c *socksTestClient) SendRequest(method crudMethod, url *URL, _ MikrotikItem, result interface{}) error {
	*c.asked = true
	res, ok := result.(*MikrotikItem)
	if !ok || method != crudRead || url.Path != "/ip/socks" {
		return fmt.Errorf("method %v of %s", method, url.Path)
	}
	*res = c.item
	return c.fail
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
