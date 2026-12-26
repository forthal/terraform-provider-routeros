variable "socks_password" {
  type      = string
  sensitive = true
}

resource "routeros_ip_socks_users" "admin" {
  name     = "admin"
  password = var.socks_password
}

resource "routeros_ip_socks_access" "lan" {
  action      = "allow"
  src_address = "192.168.88.0/24"
}

# What no rule matches is allowed, so the last rule refuses the rest.
resource "routeros_ip_socks_access" "rest" {
  action = "deny"

  depends_on = [routeros_ip_socks_access.lan]
}

resource "routeros_ip_socks" "socks" {
  enabled     = true
  version     = "5"
  auth_method = "password"

  # The server starts after its rules and users, and a destroy stops it before them.
  depends_on = [routeros_ip_socks_access.rest, routeros_ip_socks_users.admin]
}
