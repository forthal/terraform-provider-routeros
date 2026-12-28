resource "routeros_interface_bridge" "lan" {
  name          = "bridge-lan"
  igmp_snooping = true
}

resource "routeros_interface_bridge_port" "tv" {
  bridge    = routeros_interface_bridge.lan.name
  interface = "ether3"
}

resource "routeros_interface_bridge_mdb" "tv" {
  bridge    = routeros_interface_bridge.lan.name
  group     = "239.192.0.1"
  interface = [routeros_interface_bridge_port.tv.interface]
}
