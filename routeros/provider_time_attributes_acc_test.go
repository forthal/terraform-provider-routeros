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
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/interface/bridge", "routeros_interface_bridge"),
				Steps: []resource.TestStep{
					{Config: testAccTimeAttributesConfig("90", "20", "3600")},
					{
						Config: testAccTimeAttributesConfig("90s", "20s", "60m"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						Config: testAccTimeAttributesConfig("120s", "24", "3600s"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("routeros_interface_bridge.t049", "arp_timeout", "2m"),
							resource.TestCheckResourceAttr("routeros_interface_bridge.t049", "max_message_age", "24s"),
							resource.TestCheckResourceAttr("routeros_interface_vrrp.t049", "interval", "2m"),
							resource.TestCheckResourceAttr("routeros_ip_dhcp_server.t049", "bootp_lease_time", "2m"),
							resource.TestCheckResourceAttr("routeros_ip_dhcp_server_lease.t049", "lease_time", "2m"),
							resource.TestCheckResourceAttr("routeros_wifi_aaa.t049", "interim_update", "2m"),
							resource.TestCheckResourceAttr("routeros_ip_firewall_mangle.t049", "address_list_timeout", "2m"),
							resource.TestCheckResourceAttr("routeros_system_scheduler.t049", "interval", "2m"),
						),
					},
				},
			})
		})
	}
}

// testAccTimeAttributesConfig has the time t where RouterOS takes 1m30s and
// 2m, the maximum message age of a bridge (6s..40s), and an hour for what has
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
	interval    = $T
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
