# The access point does not pass on the MAC addresses behind it, so they get the one of the bridge.
resource "routeros_interface_bridge_nat" "wifi" {
  chain              = "srcnat"
  action             = "src-nat"
  out_interface      = "wifi1"
  src_mac_address    = "02:00:00:00:00:10/FF:FF:FF:FF:FF:FF"
  to_src_mac_address = "02:00:00:00:00:01"
}
