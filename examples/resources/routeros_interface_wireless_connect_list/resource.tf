resource "routeros_interface_wireless_connect_list" "test" {
  comment          = "uplink"
  interface        = "wlan0"
  security_profile = "test-secp"
}
