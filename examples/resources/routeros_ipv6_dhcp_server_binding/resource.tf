resource "routeros_ipv6_pool" "lan" {
  name          = "lan"
  prefix        = "2001:db8:a::/48"
  prefix_length = 64
}

resource "routeros_ipv6_dhcp_server" "lan" {
  name        = "lan"
  interface   = "bridge"
  prefix_pool = routeros_ipv6_pool.lan.name
}

# The router behind the bridge gets the same prefix each time.
resource "routeros_ipv6_dhcp_server_binding" "office" {
  server  = routeros_ipv6_dhcp_server.lan.name
  duid    = "0x00030001020000000101"
  iaid    = 1
  ia_type = "pd"
  address = "2001:db8:a:1::/64"
}
