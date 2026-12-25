# The access point accepts one MAC address only, so the device behind the bridge sends with that one.
resource "routeros_interface_bridge_nat" "wifi" {
  chain              = "srcnat"
  action             = "src-nat"
  out_interface      = "wifi1"
  src_mac_address    = "02:00:00:00:00:10/FF:FF:FF:FF:FF:FF"
  to_src_mac_address = "02:00:00:00:00:01"
}
