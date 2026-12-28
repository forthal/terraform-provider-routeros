variable "tunnel_secret" {
  type      = string
  sensitive = true
}

resource "routeros_interface_eoipv6" "branch" {
  name           = "eoipv6-branch"
  remote_address = "2001:db8::2"
  tunnel_id      = 10
  ipsec_secret   = var.tunnel_secret
}
