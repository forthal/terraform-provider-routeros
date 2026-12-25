package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// A MAC address with dashes or in lower case reaches the router, and the next
// plan is empty (each step checks that).
func TestAccMacAddressForms(t *testing.T) {
	config := func(mac string) string {
		return providerConfig + `
resource "routeros_ip_arp" "test" {
  address     = "192.0.2.35"
  interface   = "ether3"
  mac_address = "` + mac + `"
}
resource "routeros_interface_bridge" "test" {
  name      = "t035mac"
  auto_mac  = false
  admin_mac = "` + mac + `"
}
resource "routeros_ip_firewall_nat" "test" {
  chain           = "srcnat"
  action          = "accept"
  disabled        = true
  src_mac_address = "` + mac + `"
}
`
	}
	check := func(mac string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr("routeros_ip_arp.test", "/ip/arp", "mac-address", mac),
			testCheckRouterItemAttr("routeros_interface_bridge.test", "/interface/bridge", "admin-mac", mac),
			testCheckRouterItemAttr("routeros_ip_firewall_nat.test", "/ip/firewall/nat", "src-mac-address", mac),
		)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/arp", "routeros_ip_arp"),
				Steps: []resource.TestStep{
					{Config: config("02-00-00-00-35-ab"), Check: check("02:00:00:00:35:AB")},
					{Config: config("02:00:00:00:35:ab"), PlanOnly: true},
					{Config: config("02-00-00-00-35-ac"), Check: check("02:00:00:00:35:AC")},
					{Config: config("0200.0000.35ad"), Check: check("02:00:00:00:35:AD")},
					{Config: config("02.00.00.00.35.ae"), Check: check("02:00:00:00:35:AE")},
					{Config: config("0200000035af"), Check: check("02:00:00:00:35:AF")},
					{Config: config("2:0:0:0:35:b"), Check: check("02:00:00:00:35:0B")},
					{Config: config("020000-0035b1"), Check: check("02:00:00:00:35:B1")},
					{Config: config("0200:0000:35b2"), Check: check("02:00:00:00:35:B2")},
				},
			})
		})
	}
}

// The resources that took a MAC address only as RouterOS writes it, or not behind "!".
func TestAccMacAddressFormsTaken(t *testing.T) {
	config := func(mac string) string {
		config := providerConfig + `
resource "routeros_wifi_access_list" "test" {
  action      = "accept"
  disabled    = true
  mac_address = "` + mac + `"
}
resource "routeros_wifi_provisioning" "test" {
  action    = "none"
  disabled  = true
  radio_mac = "` + mac + `"
}
`
		for name, chain := range map[string]string{
			"ip_firewall_filter": "input", "ip_firewall_mangle": "input", "ip_firewall_nat": "srcnat", "ip_firewall_raw": "prerouting",
			"ipv6_firewall_filter": "input", "ipv6_firewall_mangle": "input", "ipv6_firewall_nat": "srcnat",
		} {
			config += `
resource "routeros_` + name + `" "test" {
  chain           = "` + chain + `"
  action          = "accept"
  disabled        = true
  src_mac_address = "!` + mac + `"
}
`
		}
		return config
	}
	check := func(mac string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr("routeros_wifi_access_list.test", "/interface/wifi/access-list", "mac-address", mac),
			testCheckRouterItemAttr("routeros_wifi_provisioning.test", "/interface/wifi/provisioning", "radio-mac", mac),
			testCheckRouterItemAttr("routeros_ip_firewall_filter.test", "/ip/firewall/filter", "src-mac-address", "!"+mac),
			testCheckRouterItemAttr("routeros_ip_firewall_mangle.test", "/ip/firewall/mangle", "src-mac-address", "!"+mac),
			testCheckRouterItemAttr("routeros_ip_firewall_nat.test", "/ip/firewall/nat", "src-mac-address", "!"+mac),
			testCheckRouterItemAttr("routeros_ip_firewall_raw.test", "/ip/firewall/raw", "src-mac-address", "!"+mac),
			testCheckRouterItemAttr("routeros_ipv6_firewall_filter.test", "/ipv6/firewall/filter", "src-mac-address", "!"+mac),
			testCheckRouterItemAttr("routeros_ipv6_firewall_mangle.test", "/ipv6/firewall/mangle", "src-mac-address", "!"+mac),
			testCheckRouterItemAttr("routeros_ipv6_firewall_nat.test", "/ipv6/firewall/nat", "src-mac-address", "!"+mac),
		)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/firewall/filter", "routeros_ip_firewall_filter"),
				Steps: []resource.TestStep{
					{Config: config("02-00-00-00-35-ab"), Check: check("02:00:00:00:35:AB")},
					{Config: config("02:00:00:00:35:ab"), PlanOnly: true},
					{Config: config("0200.0000.35ac"), Check: check("02:00:00:00:35:AC")},
					{Config: config("02.00.00.00.35.ad"), Check: check("02:00:00:00:35:AD")},
					{Config: config("2:0:0:0:35:e"), Check: check("02:00:00:00:35:0E")},
					{Config: config("020000-0035af"), Check: check("02:00:00:00:35:AF")},
					{Config: config("0200:0000:35b0"), Check: check("02:00:00:00:35:B0")},
				},
			})
		})
	}
}
