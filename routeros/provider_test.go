package routeros

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var testAccProvider *schema.Provider
var testAccProviderFactories map[string]func() (*schema.Provider, error)
var testNames = []string{"API", "REST"}

var reHost = regexp.MustCompile(`^(?:\S+://)?(\S+?)(?::\d+)*$`)
var reVersion = regexp.MustCompile(`\d+`)

var providerConfig = `
provider "routeros" {
	insecure = true
}
`

func init() {
	testAccProvider = Provider()
	testAccProviderFactories = map[string]func() (*schema.Provider, error){
		"routeros": func() (*schema.Provider, error) {
			return testAccProvider, nil
		},
	}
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

}

func testAccPreCheck(t *testing.T) {
	if os.Getenv("ROS_HOSTURL") == "" ||
		os.Getenv("ROS_USERNAME") == "" {
		t.Fatal("Environment variables (ROS_HOSTURL & ROS_USERNAME) must be set for testing")
	}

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
		cApi, _ := testAccProvider.Meta().(*ApiClient)
		cRest, _ := testAccProvider.Meta().(*RestClient)
		var testTransport TransportType

		switch testAccProvider.Meta().(type) {
		case *ApiClient:
			testTransport = TransportAPI
		case *RestClient:
			testTransport = TransportREST
		default:
			panic("[testCheckResourceDestroy] wrong transport type")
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
				// Escaping spaces!
				req, err := http.NewRequest("GET",
					fmt.Sprintf("%s/rest%s?%s=%s", cRest.HostURL, resourcePath, idName, strings.Replace(id, " ", "%20", -1)), nil)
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

				if buf, _ := io.ReadAll(res.Body); string(buf) != "[]" {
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

		client := testAccProvider.Meta().(Client)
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

// testRequireHardware skips a test of hardware no CHR has. ROS_HARDWARE lists
// what the router of the test has: switch (a switch chip), switch-vlan (one
// with a VLAN table and VLAN modes of its ports, which an IPQ-PPE has not),
// wireless (a card of the wireless package). A run against a real test router
// sets it (see tools/schema_changes/README.md, -hardware), e.g.
// switch,switch-vlan,wireless on a hAP ac3 and switch on a hAP ax3. Without
// it the test is skipped.
func testRequireHardware(t *testing.T, feature string) {
	for _, f := range strings.Split(os.Getenv("ROS_HARDWARE"), ",") {
		if f == feature {
			return
		}
	}
	t.Skipf("needs a router with %s (ROS_HARDWARE=%q)", feature, os.Getenv("ROS_HARDWARE"))
}

// testOnCHR runs check only on a CHR. A real router reports less of what a
// virtual one always has: a port without a cable is not running and has no
// actual path cost in a bridge, and a port without an SFP or MDI-X has no
// field for it. The board name comes from the router of the test.
func testOnCHR(check resource.TestCheckFunc) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, err := ReadItems(nil, "/system/resource", testAccProvider.Meta().(Client))
		if err != nil {
			return err
		}
		if len(*res) == 0 || (*res)[0]["board-name"] != "CHR" {
			return nil
		}
		return check(s)
	}
}
