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
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccIpServiceConfig(),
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

func testAccIpServiceConfig() string {
	return providerConfig + `

resource "routeros_ip_service" "telnet" {
	numbers  = "telnet"
	disabled = true
	port     = 23
}
`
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
