resource "routeros_ipv6_dhcp_relay_option" "site" {
  name  = "site"
  code  = 65001
  value = "'building-1'"
}

resource "routeros_ipv6_dhcp_relay" "lan" {
  name         = "lan"
  interface    = "bridge"
  dhcp_server  = ["2001:db8::1"]
  dhcp_options = ["client_mac", routeros_ipv6_dhcp_relay_option.site.name]
}
