package routeros

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Values that RouterOS reads back in another form: the plan after each apply
// is empty (resource.Test checks it). The second step writes only the first
// value of each pair, or an address without its port: the second one is then
// that of a new item, although RouterOS alone would keep the old one.
func TestAccNormalisedAttributes(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/simple", "routeros_queue_simple"),
				Steps: []resource.TestStep{
					{
						Config: testAccNormalisedAttributesConfig("10M/5M", "10s/5s", "1/2", "default/default",
							"192.0.2.9:8080", "20s-1m", "30m"),
					},
					{
						Config: testAccNormalisedAttributesConfig("20M", "20s", "3", "ethernet-default", "192.0.2.8", "200s-600s", "0s"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemValues("routeros_queue_simple.t049", "/queue/simple", "max-limit", "20000000/0"),
							testCheckRouterItemValues("routeros_queue_simple.t049", "/queue/simple", "burst-time", "20s/0s"),
							testCheckRouterItemValues("routeros_queue_simple.t049", "/queue/simple", "priority", "3/8"),
							testCheckRouterItemValues("routeros_queue_simple.t049", "/queue/simple", "queue", "ethernet-default/default-small"),
							testCheckRouterItemValues("routeros_ppp_profile.t049", "/ppp/profile", "queue-type", "ethernet-default/default-small"),
							testCheckRouterItemValues("routeros_ip_hotspot_profile.t049", "/ip/hotspot/profile",
								"http-proxy", "192.0.2.8:0"),
							testCheckRouterItemValues("routeros_ipv6_neighbor_discovery.t049", "/ipv6/nd", "ra-lifetime", "none"),
						),
					},
					{
						Config: testAccNormalisedAttributesConfig("20M/5M", "20s/5s", "3/8", "default/default-small",
							"192.0.2.8:0", "20s-1m", "none"),
						Check: testCheckRouterItemValues("routeros_queue_simple.t049", "/queue/simple", "max-limit", "20000000/5000000"),
					},
					{
						Config: testAccNormalisedAttributesConfig("0", "0s", "3", "default", "192.0.2.8", "20s-1m", "none"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemValues("routeros_queue_simple.t049", "/queue/simple", "max-limit", "0/0"),
							testCheckRouterItemValues("routeros_queue_simple.t049", "/queue/simple", "burst-time", "0s/0s"),
						),
					},
				},
			})
		})
	}
}

func testAccNormalisedAttributesConfig(rate, time, priority, queue, proxy, interval, lifetime string) string {
	return fmt.Sprintf(`%s
resource "routeros_interface_bridge" "t049" {
  name = "t049n"
}

resource "routeros_ip_address" "t049" {
  address   = "192.0.2.1"
  interface = routeros_interface_bridge.t049.name
}

resource "routeros_queue_simple" "t049" {
  name            = "t049n"
  target          = ["192.0.2.1/32"]
  disabled        = true
  max_limit       = "%[2]s"
  limit_at        = "%[2]s"
  burst_limit     = "%[2]s"
  burst_threshold = "%[2]s"
  burst_time      = "%[3]s"
  priority        = "%[4]s"
  queue           = "%[5]s"
}

resource "routeros_ppp_profile" "t049" {
  name       = "t049n"
  queue_type = "%[5]s"
}

resource "routeros_ip_hotspot_profile" "t049" {
  name           = "t049n"
  html_directory = "t049n"
  http_proxy     = "%[6]s"
}

resource "routeros_ipv6_neighbor_discovery" "t049" {
  interface   = routeros_interface_bridge.t049.name
  disabled    = true
  ra_interval = "%[7]s"
  ra_lifetime = "%[8]s"
}

resource "routeros_wifi_interworking" "t049" {
  name       = "t049n"
  realms_raw = ["00045465737401020d00"]
}
`, providerConfig, rate, time, priority, queue, proxy, interval, lifetime)
}

// Settings that RouterOS reads back in another form. The test puts the old
// values back.
func TestAccNormalisedSettings(t *testing.T) {
	config := func(mask, server, address, mac string) string {
		return fmt.Sprintf(`%s
resource "routeros_ip_settings" "t049" {
  icmp_rate_mask = "%s"
}

resource "routeros_tool_sniffer" "t049" {
  enabled               = false
  streaming_enabled     = true
  filter_interface      = ["ether1"]
  streaming_server      = "%s"
  filter_src_ip_address  = ["%s"]
  filter_src_mac_address = ["%s"]
}
`, providerConfig, mask, server, address, mac)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					testRestoreItem(t, "/ip/settings", nil, "icmp-rate-mask")
					testRestoreItem(t, "/tool/sniffer", nil, "streaming-server", "filter-src-ip-address",
						"filter-src-mac-address", "filter-interface", "streaming-enabled")
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("6169", "192.0.2.9:9000", "192.0.2.1", "02:00:00:00:01:0a")},
					{
						Config: config("0x1819", "192.0.2.8", "192.0.2.1/32", "02:00:00:00:01:0A/ff:ff:ff:ff:ff:ff"),
						Check: func(*terraform.State) error {
							item, err := testReadItem("/tool/sniffer", nil)
							if err == nil && item["streaming-server"] != "192.0.2.8:37008" {
								err = fmt.Errorf("streaming-server = %q", item["streaming-server"])
							}
							return err
						},
					},
				},
			})
		})
	}
}

// The hold-time of a button is a range: a single time is the shortest one, and
// the longest is 1m then, although RouterOS alone would keep the old one.
func TestAccButtonHoldTime(t *testing.T) {
	testRequireHardware(t, "wps-button")
	const path = "/system/routerboard/wps-button"
	step := func(value, want string) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(`%s
resource "routeros_system_routerboard_button_wps" "t049" {
  enabled   = false
  hold_time = "%s"
}
`, providerConfig, value),
			Check: func(*terraform.State) error {
				item, err := testReadItem(path, nil)
				if err == nil && item["hold-time"] != want {
					err = fmt.Errorf("hold-time = %q, want %q", item["hold-time"], want)
				}
				return err
			},
		}
	}
	t.Run("RouterOS refuses the same", func(t *testing.T) {
		if os.Getenv(resource.EnvTfAcc) == "" {
			t.Skip("needs a router (TF_ACC)")
		}
		testAccPreCheck(t)
		testSetTransportEnv(t, "API")
		testRestoreItem(t, path, nil, "hold-time")
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(closeClient)
		for i, values := range validatedAttributes[path]["hold_time"] {
			for _, v := range strings.Split(values, "|") {
				err := c.SendRequest(crudPost, &URL{Path: path}, MikrotikItem{"hold-time": v}, nil)
				if i == 0 && err != nil || i == 1 && (err == nil || !reRefusedValue.MatchString(err.Error())) {
					t.Errorf("hold-time = %q: %v", v, err)
				}
			}
		}
	})
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					testRestoreItem(t, path, nil, "hold-time")
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					step("10s..30s", "10s..30s"),
					step("10s", "10s..1m"),
					step("20..40", "20s..40s"),
					{Config: step("2m", "").Config, ExpectError: regexp.MustCompile(`no\s+time\s+over\s+1m`)},
					step("0s", "0s..1m"),
				},
			})
		})
	}
}

// The filters of the sniffer: RouterOS alone would keep the old prefix length
// or mask of an address that is written without one.
func TestAccSnifferFilters(t *testing.T) {
	const mac, half, full = "02:00:00:00:01:0A", "/FF:FF:FF:00:00:00", "/FF:FF:FF:FF:FF:FF"
	step := func(addresses, macs, wantAddresses, wantMacs string) resource.TestStep {
		var attrs, checks = "", []resource.TestCheckFunc{}
		for _, dir := range []string{"", "src_", "dst_"} {
			for attr, v := range map[string][2]string{"ip_address": {addresses, wantAddresses}, "mac_address": {macs, wantMacs}} {
				name := "filter_" + dir + attr
				if v[0] != "" {
					attrs += fmt.Sprintf("  %s = [\"%s\"]\n", name, strings.ReplaceAll(v[0], ",", `", "`))
				}
				checks = append(checks, func(*terraform.State) error {
					item, err := testReadItem("/tool/sniffer", nil)
					if err != nil {
						return err
					}
					got := strings.Split(item[SnakeToKebab(name)], ",")
					slices.Sort(got)
					if strings.Join(got, ",") != v[1] {
						return fmt.Errorf("%s = %q, want %q", name, got, v[1])
					}
					return nil
				})
			}
		}
		return resource.TestStep{
			Config: fmt.Sprintf(`%s
resource "routeros_tool_sniffer" "t049" {
  enabled           = false
  streaming_enabled = true
  filter_interface  = ["ether1"]
%s}
`, providerConfig, attrs),
			Check: resource.ComposeTestCheckFunc(checks...),
		}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					testRestoreItem(t, "/tool/sniffer", nil, "filter-ip-address", "filter-src-ip-address",
						"filter-dst-ip-address", "filter-mac-address", "filter-src-mac-address", "filter-dst-mac-address",
						"filter-interface", "streaming-enabled")
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					step("192.0.2.1/24", mac+half, "192.0.2.1/24", mac+half),
					step("192.0.2.1", mac, "192.0.2.1/32", mac+full),
					step("192.0.2.1/24,198.51.100.1/16", mac+half, "192.0.2.1/24,198.51.100.1/16", mac+half),
					step("192.0.2.9,198.51.100.1,203.0.113.0/24", "02:00:00:00:01:0b,"+mac+half,
						"192.0.2.9/32,198.51.100.1/32,203.0.113.0/24", mac+half+",02:00:00:00:01:0B"+full),
					step("192.0.2.1", "!"+mac+",02:00:00:00:01:0b", "192.0.2.1/32", "!"+mac+full+",02:00:00:00:01:0B"+full),
					// Removed from the configuration, a filter is cleared.
					step("", "", "", ""),
				},
			})
		})
	}
}
