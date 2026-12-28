variable "socks_password" {
  type      = string
  sensitive = true
}

resource "routeros_ip_socksify" "upstream" {
  name            = "upstream"
  disabled        = false
  socks5_server   = "192.0.2.10"
  socks5_user     = "router"
  socks5_password = var.socks_password
}
