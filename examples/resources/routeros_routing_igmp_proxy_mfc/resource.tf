resource "routeros_routing_igmp_proxy_interface" "wan" {
  interface = "ether1"
  upstream  = true
}

resource "routeros_routing_igmp_proxy_interface" "lan" {
  interface = "bridge"
}

resource "routeros_routing_igmp_proxy_mfc" "stream" {
  group                 = "239.192.0.1"
  source                = "192.0.2.10"
  upstream_interface    = routeros_routing_igmp_proxy_interface.wan.interface
  downstream_interfaces = [routeros_routing_igmp_proxy_interface.lan.interface]
}
