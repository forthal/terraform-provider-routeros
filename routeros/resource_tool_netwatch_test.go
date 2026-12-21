package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testToolNetwatch = "routeros_tool_netwatch.test"

func TestAccToolNetwatchTest_basic(t *testing.T) {
	// t.Parallel()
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
						Config: testAccToolNetwatchConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testToolNetwatch),
							resource.TestCheckResourceAttr(testToolNetwatch, "name", "watch-google-pdns"),
							resource.TestCheckResourceAttr(testToolNetwatch, "host", "8.8.8.8"),
							resource.TestCheckResourceAttr(testToolNetwatch, "interval", "30s"),
							resource.TestCheckResourceAttr(testToolNetwatch, "up_script", ":log info \"Ping to 8.8.8.8 successful\""),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.http", "http_codes", "200-299"),
						),
					},
					{
						Config: testAccToolNetwatchConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testToolNetwatch),
							resource.TestCheckResourceAttr(testToolNetwatch, "name", "watch-google-pdns"),
							resource.TestCheckResourceAttr(testToolNetwatch, "host", "8.8.8.8"),
							resource.TestCheckResourceAttr(testToolNetwatch, "interval", "30s"),
							resource.TestCheckResourceAttr(testToolNetwatch, "up_script", ":log info \"Ping to 8.8.8.8 successful\""),
						),
					},
				},
			})

		})
	}
}

func testAccToolNetwatchConfig() string {
	return fmt.Sprintf(`%v
resource "routeros_tool_netwatch" "test" {
  name      = "watch-google-pdns"
  type      = "icmp"
  host      = "8.8.8.8"
  interval  = "30s"
  up_script = ":log info \"Ping to 8.8.8.8 successful\""
  thr_max   = "400ms"
}

resource "routeros_tool_netwatch" "http" {
  name       = "watch-http"
  type       = "http-get"
  host       = "127.0.0.1"
  interval   = "1m"
  http_codes = "200-299"
}
`, providerConfig)
}

func TestAccToolNetwatchTest_dnsHttps(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/tool/netwatch", "routeros_tool_netwatch"),
				Steps: []resource.TestStep{
					{
						Config: testAccToolNetwatchDnsHttpsConfig(""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId("routeros_tool_netwatch.dns"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.dns", "type", "dns"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.dns", "host", "example.com"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.dns", "dns_server", "192.0.2.53"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.dns", "record_type", "AAAA"),
							testResourcePrimaryInstanceId("routeros_tool_netwatch.https"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "type", "https-get"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "host", "192.0.2.1"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "port", "443"),
						),
					},
					{
						Config: testAccToolNetwatchDnsHttpsConfig(`
  certificate         = routeros_system_certificate.netwatch.name
  check_certificate   = true
  ignore_initial_down = true
  ignore_initial_up   = true`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "certificate", "netwatch-test-ca"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "check_certificate", "true"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "ignore_initial_down", "true"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "ignore_initial_up", "true"),
						),
					},
					{
						// Leaving certificate out does not change it on the router.
						Config: testAccToolNetwatchDnsHttpsConfig(`
  check_certificate   = false
  ignore_initial_down = false
  ignore_initial_up   = false`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr("routeros_tool_netwatch.https", "/tool/netwatch", "certificate", "netwatch-test-ca"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "check_certificate", "false"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "ignore_initial_down", "false"),
							resource.TestCheckResourceAttr("routeros_tool_netwatch.https", "ignore_initial_up", "false"),
						),
					},
					{
						Config: testAccToolNetwatchDnsHttpsConfig(`
  certificate         = ""`),
						Check: testCheckRouterItemAttr("routeros_tool_netwatch.https", "/tool/netwatch", "certificate", ""),
					},
				},
			})
		})
	}
}

func testAccToolNetwatchDnsHttpsConfig(httpsAttrs string) string {
	return fmt.Sprintf(`%v
resource "routeros_system_certificate" "netwatch" {
  name        = "netwatch-test-ca"
  common_name = "netwatch-test-ca"
  key_usage   = ["key-cert-sign", "crl-sign"]
  trusted     = true
  sign {
  }
}
resource "routeros_tool_netwatch" "dns" {
  name        = "watch-dns"
  type        = "dns"
  host        = "example.com"
  dns_server  = "192.0.2.53"
  record_type = "AAAA"
  interval    = "1m"
}

resource "routeros_tool_netwatch" "https" {
  name     = "watch-https"
  type     = "https-get"
  host     = "192.0.2.1"
  port     = 443
  interval = "1m"%v
}
`, providerConfig, httpsAttrs)
}
