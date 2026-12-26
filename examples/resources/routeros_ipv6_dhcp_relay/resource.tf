resource "routeros_ipv6_dhcp_relay" "lan" {
  name        = "lan"
  interface   = "bridge"
  dhcp_server = ["2001:db8::1"]
}
