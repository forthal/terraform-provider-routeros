package routeros

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var testAccProvider *schema.Provider

type protoFactories = map[string]func() (tfprotov5.ProviderServer, error)

// testAccProviderFactories is testAccProvider as Terraform gets it, with the layer of
// provider_left_out_attributes.go, and with the check of clearedServer.
var testAccProviderFactories protoFactories
var testNames = []string{"API", "REST"}

var reHost = regexp.MustCompile(`^(?:\S+://)?(\S+?)(?::\d+)*$`)
var reVersion = regexp.MustCompile(`\d+`)

// providerConfig leaves the connection to the environment: testenv exports
// ROS_INSECURE=true for its CHRs, and ROS_CA_CERTIFICATE, which insecure
// would conflict with, works too.
var providerConfig = `
provider "routeros" {
}
`

func init() {
	testAccProvider = seesNewItems(Provider())
	testAccProviderFactories = protoFactories{
		"routeros": func() (tfprotov5.ProviderServer, error) { return testServer(testAccProvider), nil },
	}
}

var reRouterOSType = regexp.MustCompile(`\brouteros_\w+`)

// testBreakProvider changes the provider of testUnitTest: a test that has to fail
// (brokenLifecycles) sets it, in a process of its own.
var testBreakProvider func(p *schema.Provider)

// testUnitTest is resource.UnitTest with a provider that has only what the steps name.
func testUnitTest(t *testing.T, c resource.TestCase) {
	t.Helper()
	c.IsUnitTest = true
	testWithUsed(t, c)
}

// testWithUsed runs a test with a provider that has only what the steps name.
// Terraform reads the schema of the whole provider with each of its commands, ten in
// a step, and that takes nearly half of the time.
func testWithUsed(t *testing.T, c resource.TestCase) {
	t.Helper()
	whole := testAccProvider
	defer func() { testAccProvider = whole }()
	testAccProvider = seesNewItems(testOnlyUsed(Provider(), c.Steps))
	if testBreakProvider != nil {
		testBreakProvider(testAccProvider)
	}
	resource.Test(t, c)
}

// testOnlyUsed removes from a provider what the steps do not name.
func testOnlyUsed(p *schema.Provider, steps []resource.TestStep) *schema.Provider {
	used := map[string]bool{}
	for _, s := range steps {
		for _, name := range reRouterOSType.FindAllString(s.Config, -1) {
			used[name] = true
		}
	}
	unused := func(name string, _ *schema.Resource) bool { return !used[name] }
	maps.DeleteFunc(p.ResourcesMap, unused)
	maps.DeleteFunc(p.DataSourcesMap, unused)
	return p
}

func testCheckMinVersion(t *testing.T, version string) bool {
	// version: 6.39.1
	var current, min uint64

	if RouterOSVersion == "" {
		RouterOSVersion = os.Getenv("ROS_VERSION")
	}
	// No router (unit test run without TF_ACC): nothing to compare against.
	if RouterOSVersion == "" {
		t.Skip("RouterOS version unknown (set ROS_VERSION or run against a router with TF_ACC)")
	}

	current, err := parseRouterOSVersion(RouterOSVersion)
	if err != nil {
		t.Fatal(err)
	}

	min, err = parseRouterOSVersion(version)
	if err != nil {
		t.Fatal(err)
	}

	return current >= min
}

func testCheckMaxVersion(t *testing.T, version string) bool {
	// version: 6.39.1
	var current, max uint64

	if RouterOSVersion == "" {
		RouterOSVersion = os.Getenv("ROS_VERSION")
	}
	// No router (unit test run without TF_ACC): nothing to compare against.
	if RouterOSVersion == "" {
		t.Skip("RouterOS version unknown (set ROS_VERSION or run against a router with TF_ACC)")
	}

	current, err := parseRouterOSVersion(RouterOSVersion)
	if err != nil {
		t.Fatal(err)
	}

	max, err = parseRouterOSVersion(version)
	if err != nil {
		t.Fatal(err)
	}

	return current <= max
}

func TestCheckMinVersion(t *testing.T) {
	originalVersion := RouterOSVersion
	defer func() {
		RouterOSVersion = originalVersion
	}()

	type args struct {
		current string
		min     string
	}
	tests := []struct {
		name string
		args args
		want bool
	}{
		{"Positive #1", args{"7", "6.2.53"}, true},
		{"Positive #2", args{"7.1", "6.2.53"}, true},
		{"Positive #3", args{"7.1.35", "6.2.53"}, true},
		{"Positive #4", args{"7.1.35", "6.2"}, true},
		{"Positive #5", args{"7.1.35", "6"}, true},
		{"Positive #6", args{"7", "7"}, true},
		{"Positive #7", args{"7.1", "7.1"}, true},
		{"Positive #8", args{"7.1.53", "7.1.53"}, true},
		{"Negative #1", args{"6", "7.1.35"}, false},
		{"Negative #2", args{"6.2", "7.1.35"}, false},
		{"Negative #3", args{"6.2.53", "7.1.35"}, false},
		{"Negative #4", args{"6.2.53", "7.1"}, false},
		{"Negative #5", args{"6.2.53", "7"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RouterOSVersion = tt.args.current
			if got := testCheckMinVersion(t, tt.args.min); got != tt.want {
				t.Errorf("TestCheckMinVersion() diag got = %v, want = %v", got, tt.want)
			}
		})
	}
}

// testHostPort returns host with the port from the environment variable env,
// or with port def when env is unset (no port at all when def is empty).
// This lets the tests reach a router whose services are forwarded to
// non-default ports, e.g. several local routers at once (tools/testenv).
func testHostPort(host, env, def string) string {
	if p := os.Getenv(env); p != "" {
		return host + ":" + p
	}
	if def == "" {
		return host
	}
	return host + ":" + def
}

func testSetTransportEnv(t *testing.T, testName string) {
	host := reHost.FindStringSubmatch(os.Getenv("ROS_HOSTURL"))
	switch {
	case strings.Contains(testName, "API"):
		if err := os.Setenv("ROS_HOSTURL", "apis://"+testHostPort(host[1], "ROS_TEST_APIS_PORT", "")); err != nil {
			t.Error(err)
		}
	case strings.Contains(testName, "REST"):
		if err := os.Setenv("ROS_HOSTURL", "https://"+testHostPort(host[1], "ROS_TEST_REST_PORT", "")); err != nil {
			t.Error(err)
		}
	default:
		t.Fatal("Unsupported test name format. The test must have the suffix API or REST.")
	}
	if os.Getenv("ROS_TEST_SAFE_MODE") != "" { // any test with safe_mode, which REST does not have
		if err := os.Setenv("ROS_SAFE_MODE", strconv.FormatBool(strings.Contains(testName, "API"))); err != nil {
			t.Error(err)
		}
	}
}

func testAccPreCheck(t *testing.T) {
	if os.Getenv("ROS_HOSTURL") == "" ||
		os.Getenv("ROS_USERNAME") == "" {
		t.Fatal("Environment variables (ROS_HOSTURL & ROS_USERNAME) must be set for testing")
	}
	testRequireTestRouter(t)

	for _, v := range Provider().ResourcesMap {
		checkResourceSchema(v.Schema, t)
	}
}

func checkResourceSchema(s map[string]*schema.Schema, t *testing.T) {
	f, ok := s[MetaResourcePath]
	if !ok {
		t.Fatalf("the schema does not contain field '%v'", MetaResourcePath)
	}
	if f.Default.(string) == "" {
		t.Fatalf("the field '%v', contains no data", MetaResourcePath)
	}
	f, ok = s[MetaId]
	if !ok {
		t.Fatalf("the schema does not contain field '%v'", MetaId)
	}
	if f.Default.(int) < 1 {
		t.Fatalf("the field '%v' is not defined", MetaId)
	}
}

func testCheckResourceDestroy(resourcePath, resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c, err := testProviderClient()
		if err != nil {
			return err
		}
		c = testPlainClient(c)
		cApi, _ := c.(*ApiClient)
		cRest, _ := c.(*RestClient)
		var testTransport TransportType

		switch c.(type) {
		case *ApiClient:
			testTransport = TransportAPI
		case *RestClient:
			testTransport = TransportREST
		default:
			return fmt.Errorf("testCheckResourceDestroy: no check over a %T", c)
		}

		for _, rs := range s.RootModule().Resources {
			if rs.Type != resourceType {
				continue
			}
			id := rs.Primary.ID
			idName := IdType(Provider().ResourcesMap[resourceType].Schema[MetaId].Default.(int)).String()

			switch testTransport {
			case TransportAPI:
				cmd := []string{resourcePath + "/print", "?" + idName + "=" + id}
				// Through run, like the provider: one request at a time
				// on the shared connection.
				res, err := cApi.run(cmd)
				if err != nil {
					return nil
				}

				if len(res.Re) > 0 {
					return fmt.Errorf("resource %v %s has been found", resourceType, id)
				}
			case TransportREST:
				query := &URL{Path: resourcePath, Query: []string{idName + "=" + id}}
				req, err := http.NewRequest("GET", cRest.HostURL+"/rest"+query.GetRestURL(), nil)
				if err != nil {
					return err
				}
				req.Header.Set("Content-Type", "application/json")
				req.SetBasicAuth(cRest.Username, cRest.Password)

				res, err := cRest.Do(req)

				if err != nil {
					return err
				}

				if res == nil {
					return fmt.Errorf("the response body is empty")
				}

				if buf, _ := io.ReadAll(res.Body); strings.TrimSpace(string(buf)) != "[]" {
					return fmt.Errorf("resource %v %s has been found", resourceType, id)
				}
			}

			return nil
		}

		return nil
	}
}

// testCheckResourceExists queries the MikroTik API and retrieves the matching resource parameters
func testCheckResourceExists(name string, resourcePath string, resource *MikrotikItem) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s: resource not found in terraform state", name)
		}

		id := rs.Primary.ID
		if id == "" {
			return fmt.Errorf("%s: no id is set", name)
		}

		resourceType := strings.Split(name, ".")[0]
		resourceSchema, ok := testAccProvider.ResourcesMap[resourceType]
		if !ok {
			return fmt.Errorf("%s: schema for '%s' resource not found", name, resourceType)
		}
		idType := IdType(resourceSchema.Schema[MetaId].Default.(int))

		client, err := testProviderClient()
		if err != nil {
			return err
		}
		resources, err := ReadItems(&ItemId{Type: idType, Value: id}, resourcePath, client)
		if err != nil {
			return err
		}

		if len(*resources) == 0 {
			return fmt.Errorf("%s: resource not found", name)
		}

		if resource != nil {
			*resource = (*resources)[0]
		}

		return nil
	}
}

// testCheckRouterItemNoValue checks an attribute without a value: RouterOS
// reports it empty, or leaves it out of the reply.
func testCheckRouterItemNoValue(name, resourcePath, attr string, reported bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(name, resourcePath, &item)(s); err != nil {
			return err
		}
		if got, ok := item[attr]; got != "" || ok != reported {
			return fmt.Errorf("%s: RouterOS reports %s = %q (in the reply: %v), want no value (in the reply: %v)",
				name, attr, got, ok, reported)
		}
		return nil
	}
}

// testCheckRouterItemAttr reads the resource from the router and checks one of
// its attributes (RouterOS name). An empty want means that RouterOS reports the
// attribute empty or not at all, as for an unset one.
func testCheckRouterItemAttr(name, resourcePath, attr, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(name, resourcePath, &item)(s); err != nil {
			return err
		}
		if got := item[attr]; got != want {
			return fmt.Errorf("%s: RouterOS reports %s = %q, want %q", name, attr, got, want)
		}
		return nil
	}
}

// testRequireArch skips a test of a feature that only RouterOS of another
// architecture has (ZeroTier and Back to Home are arm64 only on CHR). The
// test environment sets ROS_ARCH; without it the test is skipped too.
func testRequireArch(t *testing.T, arch string) {
	if a := os.Getenv("ROS_ARCH"); a != arch {
		t.Skipf("needs a %s router (ROS_ARCH=%q)", arch, a)
	}
}

// testRequireDeviceMode skips a test of a feature that RouterOS device-mode
// keeps off on a fresh router (container). The test environment enables it
// with DEVICE_MODE and reports it in ROS_DEVICE_MODE.
func testRequireDeviceMode(t *testing.T, feature string) {
	for _, f := range strings.Split(os.Getenv("ROS_DEVICE_MODE"), ",") {
		if f == feature {
			return
		}
	}
	t.Skipf("needs device-mode %s=yes (make testenv-up DEVICE_MODE=%s)", feature, feature)
}

// testPlainAPIAllowed tells whether a test may log in over the plain API
// (8728), which sends the password in clear: only on a CHR of testenv, whose
// ROS_TEST_API_PORT is on 127.0.0.1, never on a real router (ROS_HARDWARE),
// where provision-hardware turns the plain API off.
func testPlainAPIAllowed() bool {
	return os.Getenv("ROS_HARDWARE") == "" && os.Getenv("ROS_TEST_API_PORT") != ""
}

// testPlainAPI skips a test that logs in over the plain API where
// testPlainAPIAllowed says no.
func testPlainAPI(t *testing.T) {
	t.Helper()
	if !testPlainAPIAllowed() {
		t.Skip("logs in over the plain API, which sends the password in clear: only on a CHR of testenv " +
			"(ROS_TEST_API_PORT set, no ROS_HARDWARE)")
	}
}

// testRequireHardware skips a test of hardware no CHR has. ROS_HARDWARE lists
// what the router of the test has: switch (a switch chip), switch-vlan (one
// with a VLAN table and VLAN modes of its ports, which an IPQ-PPE has not),
// wireless (a card of the wireless package), wps-button (a WPS button, which
// a hAP ax3 has), routerboard-settings (RouterBOARD settings that the device
// mode allows to change, routerboard=yes). A run against a real test router
// sets it (see tools/schema_changes/README.md, -hardware), e.g.
// switch,switch-vlan,wireless on a hAP ac3 and
// switch,wps-button,routerboard-settings on a hAP ax3. Without it the test is
// skipped.
func testRequireHardware(t *testing.T, feature string) {
	if !testHasHardware(feature) {
		t.Skipf("needs a router with %s (ROS_HARDWARE=%q)", feature, os.Getenv("ROS_HARDWARE"))
	}
}

func testHasHardware(feature string) bool {
	return slices.Contains(strings.Split(os.Getenv("ROS_HARDWARE"), ","), feature)
}

// testIsCHR is true for the board name of a CHR: "CHR", or "CHR QEMU
// Standard PC (...)" as a CHR of make testenv-up reports it.
func testIsCHR(board string) bool {
	return board == "CHR" || strings.HasPrefix(board, "CHR ")
}

// testOnCHR runs check only on a CHR. A real router reports less of what a
// virtual one always has: a port without a cable is not running and has no
// actual path cost in a bridge, and a port without an SFP or MDI-X has no
// field for it. The board name comes from the router of the test.
func testOnCHR(check resource.TestCheckFunc) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c, err := testProviderClient()
		if err != nil {
			return err
		}
		res, err := ReadItems(nil, "/system/resource", c)
		if err != nil {
			return err
		}
		if len(*res) == 0 || !testIsCHR((*res)[0]["board-name"]) {
			return nil
		}
		return check(s)
	}
}

// testOwnClients are the connections that testProviderClient made itself, by host and user.
var testOwnClients = struct {
	sync.Mutex
	by map[[2]string]Client
}{by: map[[2]string]Client{}}

// testProviderClient is the client of testAccProvider, for the checks of a test. The
// provider has none before a step has used it, as in the first test of a run whose first
// step has a released provider: then it connects by itself, and keeps the connection for
// the next check.
func testProviderClient() (Client, error) {
	if c, ok := testAccProvider.Meta().(Client); ok {
		return c, nil
	}
	testOwnClients.Lock()
	defer testOwnClients.Unlock()
	key := [2]string{os.Getenv("ROS_HOSTURL"), os.Getenv("ROS_USERNAME")}
	if c, ok := testOwnClients.by[key]; ok {
		return c, nil
	}
	c, _, err := testRouterClient()
	if err != nil {
		return nil, err
	}
	testOwnClients.by[key] = c
	return c, nil
}

// testProviderClientOf is testProviderClient outside a check.
func testProviderClientOf(t *testing.T) Client {
	t.Helper()
	c, err := testProviderClient()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// testRouterClient connects to the router of the test as the provider does,
// from the provider's own environment variables (ROS_HOSTURL, ROS_INSECURE,
// MIKROTIK_HOST, ...), for what runs outside a test step: the guard below and
// the clean-ups of testRestoreItem. close ends the connection of the API.
func testRouterClient() (c Client, close func(), err error) { return testRouterClientWith(nil) }

// testRouterClientWith has a configuration of the provider.
func testRouterClientWith(config map[string]any) (c Client, close func(), err error) {
	p := Provider()
	if diags := p.Configure(context.Background(), sdkterraform.NewResourceConfigRaw(config)); diags.HasError() {
		return nil, nil, fmt.Errorf("connecting to the router of the test: %v", diags)
	}
	c, ok := p.Meta().(Client)
	if !ok {
		return nil, nil, fmt.Errorf("connecting to the router of the test: a %T", p.Meta())
	}
	c = testPlainClient(c)
	close = func() {}
	if api, ok := c.(*ApiClient); ok {
		close = func() { _ = api.Close() }
	}
	return c, close, nil
}

// testPlainClient returns the client under those of bulk_read_refresh, safe_mode and hangClient: a check asks the router.
func testPlainClient(c Client) Client {
	for {
		w, ok := c.(wrappedClient)
		if !ok {
			break
		}
		c = w.under()
	}
	if safe, ok := c.(*safeModeClient); ok {
		c = safe.ApiClient
	}
	return c
}

var testRouterChecked struct {
	once sync.Once
	err  error
}

// testRequireTestRouter stops the acceptance tests on a router that is not a
// test router. They rewrite what they touch (a bridge port on ether1, VRRP and
// PPPoE on it, services, users), and 192.168.88.1 is the factory address of
// every MikroTik. A CHR is a test router; a real router only with ROS_HARDWARE
// set and the certificate template routeros-testenv, which make testenv-up
// adds and a real test router gets by hand (tools/schema_changes/README.md).
// The answer is kept for the whole run, a failure too.
func testRequireTestRouter(t *testing.T) {
	testRouterChecked.once.Do(func() {
		testRouterChecked.err = testCheckTestRouter()
	})
	if testRouterChecked.err != nil {
		t.Fatal(testRouterChecked.err)
	}
}

func testCheckTestRouter() error {
	c, close, err := testRouterClient()
	if err != nil {
		return err
	}
	defer close()
	res, err := ReadItems(nil, "/system/resource", c)
	if err != nil || len(*res) == 0 {
		return fmt.Errorf("board name of the router of the test: %v", err)
	}
	board := (*res)[0]["board-name"]
	if testIsCHR(board) {
		return nil
	}
	if os.Getenv("ROS_HARDWARE") == "" {
		return fmt.Errorf("the router of the test is a %s, not a CHR: the acceptance tests change it; "+
			"on a real test router set ROS_HARDWARE (tools/schema_changes/README.md)", board)
	}
	certs, err := ReadItemsFiltered([]string{"name=routeros-testenv"}, "/certificate", c)
	if err != nil {
		return err
	}
	if len(*certs) == 0 {
		return fmt.Errorf("the router of the test is a %s without the certificate template routeros-testenv: "+
			"the acceptance tests change it, so they run only on a router marked as a test router "+
			"(tools/schema_changes/README.md)", board)
	}
	return nil
}

// testRestoreItem puts back, when the test ends (also when it fails), the
// values an item had before it. Deleting a resource of an item that always
// exists (a port, the settings of a menu) only drops it from the state, so on
// a real router the test would leave its values behind. find picks the item
// (name=ether2); none for the settings of a menu. Each key is put back on its
// own, so one RouterOS refuses does not keep the others from coming back. A
// key not shown before (flow control of a CHR port, the SFP fields of a
// copper port) is left alone, as RouterOS may refuse to unset it, unless it
// is given as !key: one known to take an unset.
func testRestoreItem(t *testing.T, path string, find []string, keys ...string) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		return // resource.Test skips the test.
	}
	testRequireTestRouter(t)
	before, err := testReadItem(path, find)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// A new connection: the one of the test may be gone by now.
		c, close, err := testRouterClient()
		if err != nil {
			t.Errorf("putting back %s %v: %v", path, find, err)
			return
		}
		defer close()
		url := path
		if c.GetTransport() == TransportREST {
			url += "/set"
		}
		for _, k := range keys {
			k, unset := strings.CutPrefix(k, "!")
			v, ok := before[k]
			item := MikrotikItem{k: v}
			switch {
			case !ok && !unset:
				continue
			case !ok:
				item = MikrotikItem{"!" + k: ""}
			}
			if id, ok := before[".id"]; ok && find != nil {
				item[".id"] = id
			}
			if err := keepLostFields(item, path, c); err != nil {
				t.Errorf("putting back %s %s: %v", path, k, err)
				continue
			}
			if err := c.SendRequest(crudPost, &URL{Path: url}, item, nil); err != nil {
				t.Errorf("putting back %s %v %s=%s: %v", path, find, k, v, err)
			}
		}
	})
}

// testReadItem reads the one item find picks in path, or the settings of the
// menu (find nil), over a connection of its own.
func testReadItem(path string, find []string) (MikrotikItem, error) {
	c, close, err := testRouterClient()
	if err != nil {
		return nil, err
	}
	defer close()
	var res *[]MikrotikItem
	if find == nil {
		res, err = ReadItems(nil, path, c)
	} else {
		res, err = ReadItemsFiltered(find, path, c)
	}
	if err != nil {
		return nil, err
	}
	if len(*res) != 1 {
		return nil, fmt.Errorf("%s %v: %d items, want 1", path, find, len(*res))
	}
	return (*res)[0], nil
}

// testCheckMenuValue compares one of the settings of a menu with what the router has.
func testCheckMenuValue(path, field, want string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		item, err := testReadItem(path, nil)
		if err != nil {
			return err
		}
		if item[field] != want {
			return fmt.Errorf("%s: %s is %q on the router, want %q", path, field, item[field], want)
		}
		return nil
	}
}

// testRequireCHR skips a test that is only for a virtual router, and says why.
func testRequireCHR(t *testing.T, why string) {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	item, err := testReadItem("/system/resource", nil)
	if err != nil {
		t.Fatal(err)
	}
	if board := item["board-name"]; !testIsCHR(board) {
		t.Skipf("only on a virtual router, and this is a %s: %s", board, why)
	}
}

// A CHR of make testenv-up reports "CHR QEMU Standard PC (...)": testOnCHR and
// the test router guard take it for a CHR, a real router not.
func TestIsCHR(t *testing.T) {
	for board, want := range map[string]bool{
		"CHR": true, "CHR QEMU Standard PC (Q35 + ICH9, 2009)": true,
		"RBD53GR-5HacD2HnD": false, "C53UiG+5HPaxD2HPaxD": false, "CHRX": false,
	} {
		if got := testIsCHR(board); got != want {
			t.Errorf("%q: %v, want %v", board, got, want)
		}
	}
}
