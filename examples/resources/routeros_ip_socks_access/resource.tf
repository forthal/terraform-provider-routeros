resource "routeros_ip_socks_access" "lan" {
  action      = "allow"
  src_address = "192.168.88.0/24"
}

# What no rule matches is allowed, so the last rule refuses the rest.
resource "routeros_ip_socks_access" "rest" {
  action = "deny"

  depends_on = [routeros_ip_socks_access.lan]
}
