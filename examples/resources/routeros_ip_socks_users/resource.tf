variable "socks_password" {
  type      = string
  sensitive = true
}

resource "routeros_ip_socks_users" "admin" {
  name     = "admin"
  password = var.socks_password
}
