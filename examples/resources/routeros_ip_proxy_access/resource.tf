resource "routeros_ip_proxy_access" "lan" {
  action      = "allow"
  src_address = "192.168.88.0/24"
}

# What no rule matches is allowed, so the last rule refuses the rest.
resource "routeros_ip_proxy_access" "rest" {
  action = "deny"
}

resource "routeros_move_items" "proxy_access" {
  resource_path = "/ip/proxy/access"
  sequence = [
    routeros_ip_proxy_access.lan.id,
    routeros_ip_proxy_access.rest.id,
  ]
}
