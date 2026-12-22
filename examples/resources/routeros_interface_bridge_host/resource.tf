resource "routeros_interface_bridge_host" "printer" {
  bridge      = "bridge"
  interface   = "ether2"
  mac_address = "02:00:00:00:00:20"
  vid         = 10
}
