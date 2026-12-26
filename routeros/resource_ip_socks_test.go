package routeros

import (
	"errors"
	"fmt"
	"maps"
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
// and the user do not say disabled, which has to be false then. The server goes off with its line in the
// configuration, and with the destroy, and a password that is removed alone is refused.
func TestAccIpSocksServer(t *testing.T) {
	testRequireVirtualRouter(t)
	const (
		socks = "routeros_ip_socks.test"
		allow = "routeros_ip_socks_access.allow"
		rest  = "routeros_ip_socks_access.rest"
		user  = "routeros_ip_socks_users.test"
	)
	const on, off, password = "enabled = true", "enabled = false", "auth_method = \"password\""
	config := func(enabled, method, disabled string) string {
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
  %[3]s
}

resource "routeros_ip_socks" "test" {
  %[1]s
  %[2]s
  version    = "5"
  depends_on = [routeros_ip_socks_access.rest, routeros_ip_socks_users.test]
}
`, enabled, method, disabled)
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
						Config: config(on, password, ""),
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
						Config: config(off, password, "disabled = true"),
						Check: resource.ComposeTestCheckFunc(
							testSocksEnabled(false),
							resource.TestCheckResourceAttr(user, "disabled", "true"),
						),
					},
					{Config: config(on, password, "disabled = false"), Check: testSocksEnabled(true)},
					{Config: config(on, "", "disabled = false"), ExpectError: regexp.MustCompile(`the\s+server\s+stays\s+on`)},
					{
						Config: config("", password, "disabled = false"),
						Check: resource.ComposeTestCheckFunc(
							testSocksEnabled(false),
							resource.TestCheckNoResourceAttr(socks, "enabled"),
							func(*terraform.State) error {
								item, err := testReadItem("/ip/socks", nil)
								if err == nil && (item["auth-method"] != "password" || item["version"] != "5") {
									err = fmt.Errorf("auth-method=%s version=%s, want them as before", item["auth-method"], item["version"])
								}
								return err
							},
						),
					},
					{ // on again, so that the destroy has something to turn off
						Config: config(on, password, "disabled = false"),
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
		enabled       cty.Value    // null, if it is not set here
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
		"the password is removed, off on the router": {state: map[string]string{"auth_method": "password", "version": "5"}, auth: null, version: four,
			router: MikrotikItem{"enabled": "false"}},
		"the password is removed, on on the router": {state: map[string]string{"auth_method": "password", "version": "5"}, auth: null, version: five,
			router: MikrotikItem{"enabled": "true"}, want: "the server stays on"},
		"the password is removed, no answer": {state: map[string]string{"auth_method": "password"}, auth: null, version: null,
			router: MikrotikItem{}, fail: errors.New("no answer"), want: "no answer"},
		"the password is removed, on": {state: map[string]string{"auth_method": "password", "version": "5"}, auth: null, version: five, enabled: cty.True,
			want: "the server stays on"},
		"the password is removed, and turned off": {state: map[string]string{"auth_method": "password", "enabled": "true"}, auth: null, version: five, enabled: cty.False},
		"the password is removed, on is not known yet": {state: map[string]string{"auth_method": "password"}, auth: null, version: five,
			enabled: cty.UnknownVal(cty.Bool)},
		"the password is removed with enabled": {state: map[string]string{"auth_method": "password", "enabled": "true"}, auth: null, version: null},
		"none instead of the password":         {state: map[string]string{"auth_method": "password", "version": "5"}, auth: none, version: five, enabled: cty.True},
		"the version was never there":          {state: map[string]string{"auth_method": "password"}, auth: password, version: null, router: MikrotikItem{"version": "4"}, want: "the router has 4"},
		"the password comes, 4 is left":        {state: map[string]string{"version": "4"}, auth: password, version: four, want: `needs version = "5"`},
	} {
		t.Run(name, func(t *testing.T) {
			r := ResourceIpSocks()
			asked := false
			var c Client = &socksTestClient{item: tt.router, fail: tt.fail, asked: &asked}
			state := &sdkterraform.InstanceState{}
			if tt.state != nil {
				state = &sdkterraform.InstanceState{ID: "ip.socks", Attributes: tt.state}
				values := map[string]cty.Value{}
				for name, v := range tt.state {
					values[name] = cty.StringVal(v)
				}
				if v, ok := tt.state["enabled"]; ok {
					values["enabled"] = cty.BoolVal(v == "true")
				}
				state.RawState = staticTestConfig(r, values)
			}
			values := map[string]cty.Value{"auth_method": tt.auth, "version": tt.version}
			if tt.enabled != cty.NilVal {
				values["enabled"] = tt.enabled
			}
			config := staticTestConfig(r, values)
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

// Each of the three lines that make a server with a password, removed alone and together: no removal leaves a server
// that is on without its password.
func TestRemovedSocks(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const name, on, password, five = "routeros_ip_socks", "enabled = true", `auth_method = "password"`, `version = "5"`
	const stays, needs, none, off = "the server stays on", `needs version = "5"`, "No changes", "enabled = true -> null"
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpSocks})
	have := f.menus["/ip/socks"][0]
	byHand := func(item MikrotikItem) {
		f.mu.Lock()
		defer f.mu.Unlock()
		have.set(item)
	}
	byHand(MikrotikItem{"enabled": "no", "auth-method": "none", "version": "4", "port": "1080"})
	var open []MikrotikItem // the writes after which everybody would get in
	f.broken = func(_, _ string, sent MikrotikItem) bool {
		after := maps.Clone(have)
		after.set(sent)
		if BoolFromMikrotikJSON(after["enabled"]) && after["auth-method"] != "password" {
			open = append(open, sent)
		}
		return false
	}
	onRouter := func(enabled, method, version string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if have["enabled"] != enabled || have["auth-method"] != method || have["version"] != version {
			t.Errorf("the router has %v, want enabled=%s auth-method=%s version=%s", have, enabled, method, version)
		}
	}
	socks := func(args ...string) string {
		return fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", name, strings.Join(args, "\n  "))
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(command, config string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
	const plan, refused, apply = "plan", "!plan", "apply -auto-approve"

	run(apply, socks(on, password, five), "1 added")
	onRouter("yes", "password", "5")

	// One of them.
	run(refused, socks(on, five), stays, `Set auth_method = "none"`, `write auth_method = "password" and version = "5"`)
	run(refused, socks(on, password), needs)
	run(plan, socks(password, five), off, "!Warning")
	run(apply, socks(password, five), "1 changed")
	onRouter("no", "password", "5")

	// What somebody turns on by hand stays, and counts.
	run(plan, socks(password, five), none)
	byHand(MikrotikItem{"enabled": "yes"})
	run(plan, socks(password, five), none)
	run(refused, socks(five), stays)
	byHand(MikrotikItem{"enabled": "no"})
	run(apply, socks(five), "1 changed")
	onRouter("no", "none", "5")

	// Two of them, and all: not even for a moment is the server on without the password.
	for _, tt := range []struct {
		left    []string
		version string
	}{{[]string{five}, "5"}, {nil, "4"}} {
		run(apply, socks(on, password, five), "1 changed")
		run(plan, socks(tt.left...), off)
		run(apply, socks(tt.left...), "1 changed")
		onRouter("no", "none", tt.version)
		run(plan, socks(tt.left...), none)
	}
	run(apply, socks(on, password, five), "1 changed")
	run(refused, socks(on), stays)
	run(refused, socks(password), needs) // It is off then, but the password would be none for the next one who turns it on.

	// The first apply after an import turns off what the configuration does not have, with a warning.
	run("state rm "+name+".test", socks(on, password, five))
	run("import "+name+".test .", socks(password, five))
	run(refused, socks(on, five), stays)
	run(plan, socks(password, five), off, "Warning", "enabled")
	run(apply, socks(password, five), "1 changed")
	onRouter("no", "password", "5")

	f.mu.Lock()
	if len(open) > 0 {
		t.Errorf("writes that open the server for everybody: %v", open)
	}
	f.mu.Unlock()

	// Who asks for it gets it.
	run(apply, socks(on, password, five), "1 changed")
	run(apply, socks(on, `auth_method = "none"`, five), "1 changed")
	onRouter("yes", "none", "5")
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
