package routeros

import (
	"context"
	"fmt"
	"os"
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
				ProtoV5ProviderFactories: testAccProviderFactories,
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
						Config: testAccIpServiceConfig(`address = ["192.0.2.0/24", "198.51.100.20", "2001:db8::1"]`),
						Check:  testIpServiceAddresses("192.0.2.0/24", "198.51.100.20/32", "2001:db8::1/128"),
					},
					{
						// The order does not matter.
						Config:   testAccIpServiceConfig(`address = ["2001:db8::1", "198.51.100.20/32", "192.0.2.0/24"]`),
						PlanOnly: true,
					},
					{
						// By a field that RouterOS 7.24 and newer call available-from; the value
						// holds '/' and ',', which the REST query must escape. RouterOS keeps the
						// /32 and /128 it added, so the imported address differs from the config.
						ResourceName:            testIpServiceAddress,
						ImportState:             true,
						ImportStateIdFunc:       testIpServiceImportByAddress, // in the order on the router
						ImportStateVerify:       true,
						ImportStateVerifyIgnore: []string{"address"},
					},
					{
						// Leaving it out does not change the router (ADR-0003, rule 8).
						Config: testAccIpServiceConfig(""),
						Check:  testIpServiceAddresses("192.0.2.0/24", "198.51.100.20/32", "2001:db8::1/128"),
					},
					{
						// One address less, then none.
						// filter and match of the data source have the name of the attribute as well.
						Config: testAccIpServiceConfig(`address = ["192.0.2.0/24"]`) + `
data "routeros_ip_services" "address" {
	filter     = { address = "192.0.2.0/24" }
	depends_on = [routeros_ip_service.telnet]
}
data "routeros_ip_services" "match" {
	match {
		property = "address"
		values   = ["198.51.100.0/24", "192.0.2.0/24"]
	}
	depends_on = [routeros_ip_service.telnet]
}
`,
						Check: resource.ComposeTestCheckFunc(
							testIpServiceAddresses("192.0.2.0/24"),
							resource.TestCheckResourceAttr("data.routeros_ip_services.address", "services.#", "1"),
							resource.TestCheckResourceAttr("data.routeros_ip_services.address", "services.0.name", "telnet"),
							resource.TestCheckResourceAttr("data.routeros_ip_services.match", "services.#", "1"),
							resource.TestCheckResourceAttr("data.routeros_ip_services.match", "services.0.name", "telnet"),
						),
					},
					{
						Config: testAccIpServiceConfig(`address = []`),
						Check: resource.ComposeTestCheckFunc(
							testCheckSet(testIpServiceAddress, "address"),
							testIpServiceAddresses()),
					},
				},
			})
		})
	}
}

// The reverse proxy shares the port 443 with www-ssl. The test writes the port
// the service has: over REST it is connected through it.
func TestAccIpServiceTest_reverseProxy(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	const address = "routeros_ip_service.proxy"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, done, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			item, err := findIpService("name", "reverse-proxy", c)
			done()
			if err != nil {
				t.Fatal(err)
			}
			if item == nil {
				t.Skipf("RouterOS %s has no service reverse-proxy", RouterOSVersion)
			}
			resource.Test(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: fmt.Sprintf(`%v
resource "routeros_ip_service" "proxy" {
	numbers = "reverse-proxy"
	port    = %v
}
`, providerConfig, item["port"]),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "id", "reverse-proxy"),
							resource.TestCheckResourceAttr(address, "name", "reverse-proxy"),
							resource.TestCheckResourceAttr(address, "port", item["port"]),
						),
					},
					{
						ResourceName:      address,
						ImportState:       true,
						ImportStateId:     "reverse-proxy",
						ImportStateVerify: true,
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
				ProtoV5ProviderFactories: testAccProviderFactories,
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

// testIpServiceAddresses checks the addresses on the router.
func testIpServiceAddresses(want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attr, _, err := testIpServiceAddressAttr(s)
		if err != nil {
			return err
		}
		return testCheckRouterItemValues(testIpServiceAddress, "/ip/service", attr, want...)(s)
	}
}

func testIpServiceImportByAddress(s *terraform.State) (string, error) {
	_, value, err := testIpServiceAddressAttr(s)
	return "address=" + value, err
}

// testIpServiceAddressAttr is the name, available-from on RouterOS 7.24 and
// newer, and the value of address on the router.
func testIpServiceAddressAttr(s *terraform.State) (attr, value string, err error) {
	var item MikrotikItem
	if err := testCheckResourceExists(testIpServiceAddress, "/ip/service", &item)(s); err != nil {
		return "", "", err
	}
	if v, ok := item["available-from"]; ok {
		return "available-from", v, nil
	}
	return "address", item["address"], nil
}

func testAccIpServiceConfig(address string) string {
	return fmt.Sprintf(`%v

resource "routeros_ip_service" "telnet" {
	numbers  = "telnet"
	disabled = true
	port     = 23
	%v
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
