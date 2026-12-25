package routeros

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testRoutingIgmpProxyInterface = "routeros_routing_igmp_proxy_interface.test"

func TestAccRoutingIgmpProxyInterfaceTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/igmp-proxy/interface", "routeros_routing_igmp_proxy_interface"),
				Steps: []resource.TestStep{
					{
						Config: testAccRoutingIgmpProxyInterfaceConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testRoutingIgmpProxyInterface),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "alternative_subnets.0", "0.0.0.1/32"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "alternative_subnets.1", "0.0.0.2/32"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "disabled", "true"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "interface", "all"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "threshold", "5"),
						),
					},
					{
						// RouterOS 7.25 takes the query settings; earlier releases do not have them. A disabled
						// interface does not report them.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccRoutingIgmpProxyInterfaceConfig(), "threshold           = 5", `threshold           = 5
  last_member_query_interval = "2s"
  query_interval             = "1m"
  query_response_interval    = "5s"
  robustness                 = 3`, 1),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "last_member_query_interval", "2s"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "query_interval", "1m"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "query_response_interval", "5s"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterface, "robustness", "3"),
						),
					},
				},
			})

		})
	}
}

func testAccRoutingIgmpProxyInterfaceConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_routing_igmp_proxy_interface" "test" {
  alternative_subnets = ["0.0.0.1/32", "0.0.0.2/32"]
  disabled            = true
  interface           = "all"
  threshold           = 5
}
`, providerConfig)
}

const testRoutingIgmpProxyInterfaceActive = "routeros_routing_igmp_proxy_interface.active"

// An active downstream interface reports querier and source_ip_address. RouterOS 7.25 reports them as
// state.querier and state.source-ip-address (TestIgmpProxyInterfaceStateFields), but it stops answering on the menu
// for a minute, and writes a supout.rif, when an enabled downstream interface is removed or disabled, so the test
// runs on earlier releases only. Measured on 7.25.3 and on 7.26rc4, which stops answering, too.
func TestAccRoutingIgmpProxyInterfaceTest_active(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if testCheckMinVersion(t, "7.25") {
				t.Skip("RouterOS 7.25 and 7.26 hang when an enabled IGMP proxy interface is removed")
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/igmp-proxy/interface", "routeros_routing_igmp_proxy_interface"),
				Steps: []resource.TestStep{
					{
						Config: testAccRoutingIgmpProxyInterfaceActiveConfig(),
					},
					{
						// A refresh: the router reports the querier state shortly after the interface is active.
						PreConfig:    func() { testIgmpProxyWaitForQuerier(t, "igmp-proxy-test") },
						RefreshState: true,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterfaceActive, "querier", "true"),
							resource.TestCheckResourceAttr(testRoutingIgmpProxyInterfaceActive, "source_ip_address", "10.79.0.1"),
						),
					},
				},
			})
		})
	}
}

// RouterOS 7.25 reports querier and source-ip-address with a state. prefix; the counters and the query settings
// in use are not kept.
func TestIgmpProxyInterfaceStateFields(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	r := ResourceRoutingIgmpProxyInterface()
	for _, tt := range []struct {
		version string
		item    MikrotikItem
	}{
		{"7.24.8", MikrotikItem{"querier": "true", "source-ip-address": "10.79.0.1", "rx-bytes": "1", "tx-packets": "2"}},
		{"7.25.3", MikrotikItem{"state.querier": "true", "state.source-ip-address": "10.79.0.1", "state.rx-bytes": "1",
			"state.tx-packets": "2", "state.query-interval": "2m5s", "state.robustness": "2"}},
	} {
		RouterOSVersion = tt.version
		d := r.TestResourceData()
		if diags := MikrotikResourceDataToTerraform(tt.item, r.Schema, d); diags.HasError() || len(diags) > 0 {
			t.Errorf("%s: %v", tt.version, diags)
		}
		if d.Get("querier") != true || d.Get("source_ip_address") != "10.79.0.1" {
			t.Errorf("%s: querier %v, source_ip_address %v", tt.version, d.Get("querier"), d.Get("source_ip_address"))
		}
	}
}

// TestIgmpProxyInterfaceQuerySettingsRead reads an active RouterOS 7.25 downstream interface, as RouterOS
// reports it, into the state. The acceptance test cannot: on 7.25.3 it sets the query settings on a disabled
// interface, which does not report them (an enabled one hangs the menu when it is removed).
func TestIgmpProxyInterfaceQuerySettingsRead(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.25.3"
	r := ResourceRoutingIgmpProxyInterface()
	item := MikrotikItem{
		".id": "*1", "alternative-subnets": "", "disabled": "false", "inactive": "false", "interface": "ether2",
		"last-member-query-interval": "2s", "query-interval": "1m", "query-response-interval": "5s",
		"robustness": "3", "state.querier": "true", "state.query-interval": "1m", "state.robustness": "3",
		"state.rx-bytes": "0", "state.rx-packets": "0", "state.source-ip-address": "10.77.2.1",
		"state.tx-bytes": "0", "state.tx-packets": "0", "threshold": "1", "upstream": "false",
	}
	d := r.TestResourceData()
	if diags := MikrotikResourceDataToTerraform(item, r.Schema, d); len(diags) > 0 {
		t.Fatalf("read: %v", diags)
	}
	for k, want := range map[string]interface{}{
		"last_member_query_interval": "2s",
		"query_interval":             "1m",
		"query_response_interval":    "5s",
		"robustness":                 3,
		"querier":                    true,
		"source_ip_address":          "10.77.2.1",
	} {
		if got := d.Get(k); got != want {
			t.Errorf("%s = %v, want %v", k, got, want)
		}
	}
}

func testAccRoutingIgmpProxyInterfaceActiveConfig() string {
	return providerConfig + `
resource "routeros_interface_bridge" "igmp" {
  name = "igmp-proxy-test"
}

resource "routeros_ip_address" "igmp" {
  address   = "10.79.0.1/24"
  interface = routeros_interface_bridge.igmp.name
}

resource "routeros_interface_bridge" "igmp_upstream" {
  name = "igmp-proxy-test-up"
}

resource "routeros_ip_address" "igmp_upstream" {
  address   = "10.79.1.1/24"
  interface = routeros_interface_bridge.igmp_upstream.name
}

// The proxy is active only with an upstream interface.
resource "routeros_routing_igmp_proxy_interface" "upstream" {
  interface = routeros_ip_address.igmp_upstream.interface
  upstream  = true
}

resource "routeros_routing_igmp_proxy_interface" "active" {
  interface  = routeros_ip_address.igmp.interface
  depends_on = [routeros_routing_igmp_proxy_interface.upstream]
}
`
}

// testIgmpProxyWaitForQuerier waits until the router reports the querier state of the IGMP proxy interface.
func testIgmpProxyWaitForQuerier(t *testing.T, iface string) {
	t.Helper()
	for range 30 {
		items, err := ReadItemsFiltered([]string{"interface=" + iface}, "/routing/igmp-proxy/interface",
			testAccProvider.Meta().(Client))
		if err != nil {
			t.Fatal(err)
		}
		if len(*items) == 1 && ((*items)[0]["querier"] == "true" || (*items)[0]["state.querier"] == "true") {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("IGMP proxy interface %s: no querier state after 30s", iface)
}
