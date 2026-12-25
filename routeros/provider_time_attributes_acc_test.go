package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// RouterOS writes a time in its own way (90 is 1m30s). The plan after an apply
// is empty, and so is one for the same time written differently.
func TestAccTimeAttributes(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bridge", "routeros_interface_bridge"),
				Steps: []resource.TestStep{
					{
						Config: testAccTimeAttributesConfig("90", "20", "3600"),
						// A number without a unit is seconds to RouterOS, as TimeEqual takes it.
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemValues("routeros_interface_bridge.t049", "/interface/bridge",
								"arp-timeout", "1m30s"),
							testCheckRouterItemValues("routeros_ip_dhcp_server.t049", "/ip/dhcp-server",
								"lease-time", "1m30s"),
							testCheckRouterItemValues("routeros_routing_bgp_template.t049", "/routing/bgp/template",
								"hold-time", "1m30s"),
							testCheckRouterItemValues("routeros_system_scheduler.t049", "/system/scheduler",
								"interval", "1m30s"),
							testCheckRouterItemValues("routeros_wifi_aaa.t049", "/interface/wifi/aaa",
								"interim-update", "1m30s"),
						),
					},
					{
						Config: testAccTimeAttributesConfig("90s", "20s", "60m"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						Config: testAccTimeAttributesConfig("120s", "24", "3600s"),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemValues("routeros_interface_bridge.t049", "/interface/bridge",
								"arp-timeout", "2m"),
							testCheckRouterItemValues("routeros_interface_bridge.t049", "/interface/bridge",
								"max-message-age", "24s"),
							testCheckRouterItemValues("routeros_interface_vrrp.t049", "/interface/vrrp", "interval", "24s"),
							testCheckRouterItemValues("routeros_ip_dhcp_server_lease.t049", "/ip/dhcp-server/lease",
								"lease-time", "2m"),
							testCheckRouterItemValues("routeros_ip_firewall_mangle.t049", "/ip/firewall/mangle",
								"address-list-timeout", "2m"),
							testCheckRouterItemValues("routeros_system_scheduler.t049", "/system/scheduler",
								"interval", "2m"),
							testCheckRouterItemValues("routeros_wifi_aaa.t049", "/interface/wifi/aaa",
								"interim-update", "2m"),
						),
					},
				},
			})
		})
	}
}

// testAccTimeAttributesConfig has the time t where RouterOS takes 1m30s and
// 2m, age for the maximum message age of a bridge (6s..40s) and the interval of
// VRRP version 3 (up to 40.96s), and an hour for what has
// to outlast the test.
func testAccTimeAttributesConfig(t, age, hour string) string {
	return providerConfig + strings.NewReplacer("$T", fmt.Sprintf("%q", t), "$AGE", fmt.Sprintf("%q", age),
		"$HOUR", fmt.Sprintf("%q", hour)).Replace(`
resource "routeros_interface_bridge" "t049" {
	name            = "t049"
	arp_timeout     = $T
	max_message_age = $AGE
}
resource "routeros_interface_vlan" "t049" {
	name        = "t049-vlan"
	interface   = routeros_interface_bridge.t049.name
	vlan_id     = 49
	arp_timeout = $T
}
resource "routeros_interface_vrrp" "t049" {
	name        = "t049-vrrp"
	interface   = routeros_interface_bridge.t049.name
	arp_timeout = $T
	interval    = $AGE
}
resource "routeros_interface_wireguard" "t049" {
	name        = "t049-wg"
	listen_port = 51849
}
resource "routeros_interface_wireguard_peer" "t049" {
	interface            = routeros_interface_wireguard.t049.name
	public_key           = "MOZk0T2pEyBQJJbSNYKbvkCaxHoVXXVwAO1yFiHZlFQ="
	allowed_address      = ["192.0.2.49/32"]
	persistent_keepalive = $T
}
resource "routeros_ip_dhcp_server" "t049" {
	name             = "t049"
	interface        = routeros_interface_bridge.t049.name
	disabled         = true
	lease_time       = $T
	bootp_lease_time = $T
	delay_threshold  = $T
}
resource "routeros_ip_dhcp_server_lease" "t049" {
	address     = "192.0.2.49"
	mac_address = "02:00:00:00:04:09"
	lease_time  = $T
}
resource "routeros_ip_firewall_addr_list" "t049" {
	list    = "t049"
	address = "192.0.2.49"
	timeout = $HOUR
}
resource "routeros_ipv6_firewall_addr_list" "t049" {
	list    = "t049"
	address = "2001:db8::49/128"
	timeout = $HOUR
}
resource "routeros_ip_firewall_mangle" "t049" {
	chain                = "prerouting"
	action               = "add-src-to-address-list"
	address_list         = "t049"
	address_list_timeout = $T
	disabled             = true
}
resource "routeros_ip_firewall_nat" "t049" {
	chain                = "dstnat"
	action               = "add-src-to-address-list"
	address_list         = "t049"
	address_list_timeout = $T
	disabled             = true
}
resource "routeros_ip_hotspot_user_profile" "t049" {
	name           = "t049"
	add_mac_cookie = true
	idle_timeout   = $T
}
resource "routeros_ipv6_neighbor_discovery" "t049" {
	interface           = routeros_interface_bridge.t049.name
	ra_lifetime         = $HOUR
	reachable_time      = $T
	retransmit_interval = $T
}
resource "routeros_routing_bgp_template" "t049" {
	name      = "t049"
	as        = 65549
	hold_time = $T
}
resource "routeros_system_scheduler" "t049" {
	name     = "t049"
	on_event = "t049"
	disabled = true
	interval = $T
}
resource "routeros_wifi_aaa" "t049" {
	name           = "t049"
	interim_update = $T
	mac_caching    = $T
}
`)
}
