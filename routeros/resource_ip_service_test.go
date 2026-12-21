package routeros

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testIpServiceAddress = "routeros_ip_service.telnet"
const testIpServiceApi = "routeros_ip_service.api"

func TestAccIpServiceTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccIpServiceConfig(""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpServiceAddress),
							resource.TestCheckResourceAttr(testIpServiceAddress, "id", "telnet"),
							resource.TestCheckResourceAttr(testIpServiceAddress, "name", "telnet"),
							resource.TestCheckResourceAttr(testIpServiceAddress, "numbers", "telnet"),
						),
					},
					{
						// The import sets "numbers", so ImportStateVerify finds no difference.
						ResourceName:      testIpServiceAddress,
						ImportState:       true,
						ImportStateId:     "telnet",
						ImportStateVerify: true,
					},
					{
						// RouterOS 7.24 and newer call it available-from. RouterOS adds /32 and /128 to
						// hosts written without a prefix length, which must not show as a change.
						Config: testAccIpServiceConfig("192.0.2.0/24,198.51.100.20,2001:db8::1"),
						Check: resource.TestCheckResourceAttrWith(testIpServiceAddress, "address", func(value string) error {
							if !strings.Contains(value, "192.0.2.0/24") || !strings.Contains(value, "198.51.100.20") ||
								!strings.Contains(value, "2001:db8::1") {
								return fmt.Errorf("unexpected address: %q", value)
							}
							return nil
						}),
					},
					{
						// By a field that RouterOS 7.24 and newer call available-from; the value
						// holds '/' and ',', which the REST query must escape. RouterOS keeps the
						// /32 and /128 it added, so the imported address differs from the config.
						ResourceName:            testIpServiceAddress,
						ImportState:             true,
						ImportStateId:           "address=192.0.2.0/24,198.51.100.20/32,2001:db8::1/128",
						ImportStateVerify:       true,
						ImportStateVerifyIgnore: []string{"address"},
					},
					{
						Config: testAccIpServiceConfig(""),
						Check:  resource.TestCheckResourceAttr(testIpServiceAddress, "address", ""),
					},
				},
			})
		})
	}
}

// Since RouterOS 7.20, every open connection to a service adds a dynamic row
// with the service's name (upstream issue #905). An API session is held open
// for the whole test, so /ip/service lists "api" twice.
func TestAccIpServiceTest_dynamicRows(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			var session *ApiClient
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testPlainAPI(t) // the session makes a dynamic row of the plain API
					testSetTransportEnv(t, name)
					session = testIpServiceApiSession(t)
					testIpServiceWaitDynamicRow(t, session)
				},
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccIpServiceApiConfig(),
						Check: resource.ComposeTestCheckFunc(
							testIpServiceDynamicRowExists(&session),
							resource.TestCheckResourceAttr(testIpServiceApi, "id", "api"),
							resource.TestCheckResourceAttr(testIpServiceApi, "name", "api"),
							resource.TestCheckResourceAttr(testIpServiceApi, "dynamic", "false"),
							resource.TestCheckResourceAttr(testIpServiceApi, "numbers", "api"),
						),
					},
					{
						ResourceName:      testIpServiceApi,
						ImportState:       true,
						ImportStateId:     "api",
						ImportStateVerify: true,
					},
					{
						ResourceName:      testIpServiceApi,
						ImportState:       true,
						ImportStateId:     "name=api",
						ImportStateVerify: true,
					},
					{
						// By a field other than the name: only the static row is matched.
						ResourceName:      testIpServiceApi,
						ImportState:       true,
						ImportStateId:     "port=8728",
						ImportStateVerify: true,
					},
					{
						// By the ID of the static row; the resource ID becomes the service name.
						ResourceName: testIpServiceApi,
						ImportState:  true,
						ImportStateIdFunc: func(*terraform.State) (string, error) {
							item, err := findIpService("name", "api", session)
							if err != nil || item == nil {
								return "", fmt.Errorf("static api row: %v, %v", item, err)
							}
							return item[".id"], nil
						},
						ImportStateVerify: true,
					},
				},
			})
		})
	}
}

// testIpServiceApiSession opens an API session that stays open until the test ends.
func testIpServiceApiSession(t *testing.T) *ApiClient {
	t.Helper()
	host := reHost.FindStringSubmatch(os.Getenv("ROS_HOSTURL"))[1]
	c, err := newApiClient(context.Background(), testHostPort(host, "ROS_TEST_API_PORT", "8728"),
		os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// testIpServiceWaitDynamicRow waits until RouterOS lists the session as a
// dynamic row, which can take a moment after the session is opened.
func testIpServiceWaitDynamicRow(t *testing.T, session *ApiClient) {
	t.Helper()
	var err error
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if err = testIpServiceDynamicRowExists(&session)(nil); err == nil {
			return
		}
	}
	t.Fatal(err)
}

// testIpServiceDynamicRowExists checks that the router lists a dynamic "api" row,
// so the test runs into the case it is about.
func testIpServiceDynamicRowExists(session **ApiClient) resource.TestCheckFunc {
	return func(*terraform.State) error {
		res, err := ReadItemsFiltered([]string{"name=api", "dynamic=true"}, "/ip/service", *session)
		if err != nil {
			return err
		}
		if len(*res) == 0 {
			return fmt.Errorf("no dynamic api row in /ip/service")
		}
		return nil
	}
}

func testAccIpServiceConfig(address string) string {
	return fmt.Sprintf(`%v

resource "routeros_ip_service" "telnet" {
	numbers  = "telnet"
	disabled = true
	port     = 23
	address  = %q
}
`, providerConfig, address)
}

func testAccIpServiceApiConfig() string {
	return providerConfig + `

resource "routeros_ip_service" "api" {
	numbers  = "api"
	disabled = false
	port     = 8728
}
`
}

func TestPrefixListEqual(t *testing.T) {
	tests := []struct {
		name     string
		old, new string
		want     bool
	}{
		{"Empty", "", "", true},
		{"Empty vs value", "", "192.0.2.0/24", false},
		{"Empty vs any", "", "0.0.0.0/0", false},
		{"Identical", "192.0.2.0/24", "192.0.2.0/24", true},
		{"IPv4 host without prefix", "192.0.2.20", "192.0.2.20/32", true},
		{"IPv6 host without prefix", "2001:db8::1", "2001:db8::1/128", true},
		{"Host bits kept", "192.0.2.0/24", "192.0.2.1/24", false},
		{"Order", "198.51.100.0/24,192.0.2.20", "192.0.2.20/32,198.51.100.0/24", true},
		{"Whitespace", "192.0.2.0/24,198.51.100.7", "192.0.2.0/24, 198.51.100.7/32", true},
		{"Different prefix", "192.0.2.0/24", "192.0.2.0/25", false},
		{"Different host", "192.0.2.20", "192.0.2.21/32", false},
		{"Extra element", "192.0.2.0/24", "192.0.2.0/24,198.51.100.0/24", false},
		{"Not an address", "foo", "foo", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PrefixListEqual("", tt.old, tt.new, nil); got != tt.want {
				t.Errorf("PrefixListEqual(%q, %q) = %v, want %v", tt.old, tt.new, got, tt.want)
			}
		})
	}
}
