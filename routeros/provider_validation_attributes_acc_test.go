package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Values the provider refused, or failed to read back, up to release 2.9.0.
// The plan after an apply is empty, and so is one for the same number written
// in another way.
func TestAccValidatedAttributes(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bridge/filter", "routeros_interface_bridge_filter"),
				Steps: []resource.TestStep{
					{
						Config: testAccValidatedAttributesConfig("2048", "5", "128", "none", "0s"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemValues("routeros_interface_bridge_filter.vlan", "/interface/bridge/filter",
								"vlan-encap", "ip"),
							testCheckRouterItemValues("routeros_interface_bridge_filter.arp", "/interface/bridge/filter",
								"arp-packet-type", "0x5"),
							testCheckRouterItemValues("routeros_ppp_profile.t049", "/ppp/profile",
								"bridge-port-priority", "0x80"),
							testCheckRouterItemValues("routeros_wifi_access_list.t049", "/interface/wifi/access-list",
								"vlan-id", "none"),
							testCheckRouterItemValues("routeros_queue_tree.t049", "/queue/tree", "max-limit", "10000000"),
						),
					},
					{
						Config: testAccValidatedAttributesConfig(`"0x800"`, `"0x5"`, `"0x80"`, "none", "0"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						Config: testAccValidatedAttributesConfig(`"arp"`, "6", "144", "4095", "25s"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemValues("routeros_interface_bridge_filter.vlan", "/interface/bridge/filter",
								"vlan-encap", "arp"),
							testCheckRouterItemValues("routeros_interface_bridge_filter.arp", "/interface/bridge/filter",
								"arp-packet-type", "0x6"),
							testCheckRouterItemValues("routeros_ppp_profile.t049", "/ppp/profile",
								"bridge-port-priority", "0x90"),
							testCheckRouterItemValues("routeros_wifi_access_list.t049", "/interface/wifi/access-list",
								"vlan-id", "4095"),
							testCheckRouterItemValues("routeros_interface_wireguard_peer.t049", "/interface/wireguard/peers",
								"persistent-keepalive", "25s"),
						),
					},
				},
			})
		})
	}
}

func testAccValidatedAttributesConfig(encap, packetType, priority, vlan, keepalive string) string {
	return fmt.Sprintf(`%s
resource "routeros_interface_bridge_filter" "vlan" {
  chain        = "forward"
  action       = "accept"
  disabled     = true
  mac_protocol = "33024" // vlan
  vlan_encap   = %s
  vlan_id      = 4095
}

resource "routeros_interface_bridge_filter" "arp" {
  chain           = "forward"
  action          = "accept"
  disabled        = true
  mac_protocol    = "arp"
  arp_opcode      = "6" // drarp-reply
  arp_packet_type = %s
}

resource "routeros_interface_bridge_filter" "ip" {
  chain        = "forward"
  action       = "accept"
  disabled     = true
  mac_protocol = "0x0800"
  ip_protocol  = "!47" // gre
}

resource "routeros_ppp_profile" "t049" {
  name                 = "t049"
  bridge_horizon       = 0
  bridge_port_priority = %s
}

resource "routeros_wifi_access_list" "t049" {
  comment  = "t049"
  disabled = true
  action   = "accept"
  vlan_id  = "%s"
}

resource "routeros_wifi_datapath" "t049" {
  name               = "t049"
  bridge_cost        = "10"
  traffic_processing = "on-capsman-secure"
  vlan_id            = "none"
}

resource "routeros_wifi_channel" "t049" {
  name  = "t049"
  band  = "6ghz-be"
  width = "20/40/80/160/320mhz"
}

resource "routeros_interface_wireguard" "t049" {
  name        = "t049w"
  listen_port = 51849
}

resource "routeros_interface_wireguard_peer" "t049" {
  interface            = routeros_interface_wireguard.t049.name
  public_key           = "HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw="
  allowed_address      = ["192.0.2.49/32"]
  persistent_keepalive = "%s"
}

resource "routeros_queue_tree" "t049" {
  name      = "t049"
  parent    = "global"
  disabled  = true
  max_limit = "10M"
}

resource "routeros_interface_l2tp_client" "t049" {
  name                 = "t049l"
  connect_to           = "192.0.2.49"
  user                 = "t049"
  disabled             = true
  l2tpv3_cookie_length = "4-bytes"
}

resource "routeros_routing_bgp_template" "t049" {
  name = "t049"
  as   = "4259840001"
  output {
    redistribute = ["isis", "slaac"]
  }
}

resource "routeros_routing_rule" "t049" {
  action      = "mangle"
  disabled    = true
  src_address = "192.0.2.49/32"
  realm       = "7"
}

resource "routeros_system_logging" "t049" {
  action   = "memory"
  topics   = ["zerotier", "!poe-in"]
  disabled = true
}

resource "routeros_ip_firewall_mangle" "t049" {
  chain    = "prerouting"
  action   = "drop"
  disabled = true
}
`, providerConfig, encap, packetType, priority, vlan, keepalive)
}

// A state of a release, in which vlan_id was a number.
func TestAccWifiDatapathVlanIdUpgrade(t *testing.T) {
	config := func(provider, vlan string) string {
		return provider + `
resource "routeros_wifi_datapath" "upgrade" {
  name    = "t049-upgrade"
  vlan_id = ` + vlan + `
}
`
	}
	testAccStateUpgradeFromRelease(t, "/interface/wifi/datapath", "routeros_wifi_datapath.upgrade",
		config(providerConfig, "10"), config(providerConfig, "10"), "vlan_id", "10",
		config(providerConfig, `"none"`), "none")
}
