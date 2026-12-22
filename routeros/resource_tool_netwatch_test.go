package routeros

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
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
							testCheckSet("routeros_tool_netwatch.http", "http_codes", "200-299"),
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
  http_codes = ["200-299"]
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

// The settings RouterOS 7.26 added. TestAccMinVersionAttributes_olderRelease
// covers earlier releases.
func TestAccToolNetwatchTest_from726(t *testing.T) {
	if !testCheckMinVersion(t, "7.26") {
		t.Skip("needs RouterOS 7.26 or later")
	}
	const https, dns = "routeros_tool_netwatch.https", "routeros_tool_netwatch.dns"
	onRouter := func(name, attr, want string) resource.TestCheckFunc {
		return testCheckRouterItemAttr(name, "/tool/netwatch", attr, want)
	}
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
						Config: testAccToolNetwatchFrom726Config(`
  comment        = "one"
  http_host      = "netwatch.example"
  http_path      = "/status"
  sni            = "sni.example"
  thr_fail_count = 3`, `
  thr_resolve_time = "200ms"`),
						Check: resource.ComposeTestCheckFunc(
							onRouter(https, "http-host", "netwatch.example"),
							onRouter(https, "http-path", "/status"),
							onRouter(https, "sni", "sni.example"),
							onRouter(https, "thr-fail-count", "3"),
							resource.TestCheckResourceAttr(dns, "thr_resolve_time", "200ms"),
							testResourcePrimaryInstanceId(dns),
						),
					},
					{
						Config: testAccToolNetwatchFrom726Config(`
  comment        = "one"
  http_host      = "other.example"
  http_path      = "/health"
  sni            = "other-sni.example"
  thr_fail_count = 5`, `
  thr_resolve_time = "1s"`),
						Check: resource.ComposeTestCheckFunc(
							onRouter(https, "http-host", "other.example"),
							onRouter(https, "http-path", "/health"),
							onRouter(https, "sni", "other-sni.example"),
							onRouter(https, "thr-fail-count", "5"),
							resource.TestCheckResourceAttr(dns, "thr_resolve_time", "1s"),
						),
					},
					{
						// Left out: another change keeps the values on the router.
						Config: testAccToolNetwatchFrom726Config(`
  comment        = "two"`, ""),
						Check: resource.ComposeTestCheckFunc(
							onRouter(https, "comment", "two"),
							onRouter(https, "http-host", "other.example"),
							onRouter(https, "http-path", "/health"),
							onRouter(https, "sni", "other-sni.example"),
							onRouter(https, "thr-fail-count", "5"),
						),
					},
				},
			})
		})
	}
}

func testAccToolNetwatchFrom726Config(httpsAttrs, dnsAttrs string) string {
	return fmt.Sprintf(`%v
resource "routeros_tool_netwatch" "https" {
  name     = "watch-https-726"
  type     = "https-get"
  host     = "192.0.2.1"
  disabled = true%v
}

resource "routeros_tool_netwatch" "dns" {
  name       = "watch-dns-726"
  type       = "dns"
  host       = "example.com"
  dns_server = "192.0.2.53"
  disabled   = true%v
}
`, providerConfig, httpsAttrs, dnsAttrs)
}

// The router resolves a static record of its own, so the probe always gets an
// answer, and RouterOS 7.26 reports how long it took.
func TestAccToolNetwatchTest_resolveTime(t *testing.T) {
	if !testCheckMinVersion(t, "7.26") {
		t.Skip("needs RouterOS 7.26 or later")
	}
	testRestoreItem(t, "/ip/dns", nil, "allow-remote-requests")
	const probe = "routeros_tool_netwatch.test"
	config := providerConfig + `
resource "routeros_ip_dns" "test" {
  allow_remote_requests = true
}

resource "routeros_ip_dns_record" "test" {
  name    = "netwatch.test"
  type    = "A"
  address = "192.0.2.10"
}

resource "routeros_tool_netwatch" "test" {
  name        = "watch-resolve-time"
  type        = "dns"
  host        = routeros_ip_dns_record.test.name
  dns_server  = "127.0.0.1"
  record_type = "A"
  interval    = "1s"
  start_delay = "0s"
  depends_on  = [routeros_ip_dns.test]
}
`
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
						Config: config,
						Check:  testWaitRouterItemAttr(probe, "/tool/netwatch", "resolve-time", time.Minute),
					},
					{
						RefreshState: true,
						Check:        resource.TestCheckResourceAttrSet(probe, "resolve_time"),
					},
				},
			})
		})
	}
}

// testWaitRouterItemAttr waits until the router reports a value of attr.
func testWaitRouterItemAttr(name, resourcePath, attr string, timeout time.Duration) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for deadline := time.Now().Add(timeout); ; time.Sleep(time.Second) {
			var item MikrotikItem
			if err := testCheckResourceExists(name, resourcePath, &item)(s); err != nil {
				return err
			}
			if item[attr] != "" {
				return nil
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s: no %s after %v: %v", name, attr, timeout, item)
			}
		}
	}
}

// RouterOS reports resolve-time only once a probe has measured it. The tests
// run with ROS_STRICT_SCHEMA, where a field without an attribute is an error:
// with and without the field, a read must not fail, and a value RouterOS no
// longer reports does not stay in the state.
func TestToolNetwatch_resolveTimeRead(t *testing.T) {
	t.Setenv("ROS_STRICT_SCHEMA", "1")
	setTestRouterOSVersion(t, "7.26")
	res := ResourceToolNetwatch()
	d := schema.TestResourceDataRaw(t, res.Schema, nil)
	for _, want := range []string{"", "12ms345us", ""} {
		item := MikrotikItem{".id": "*1", "name": "dns", "type": "dns", "host": "example.com", "status": "up"}
		if want != "" {
			item["resolve-time"] = want
		}
		if diags := MikrotikResourceDataToTerraform(item, res.Schema, d); len(diags) > 0 {
			t.Errorf("resolve-time %q: %v", want, diags)
		}
		if got := d.Get("resolve_time"); got != want {
			t.Errorf("resolve_time = %q, want %q", got, want)
		}
	}
}
