variable "ovpn_password" {
  type      = string
  sensitive = true
}

resource "routeros_interface_ovpn_client" "office" {
  name       = "ovpn-office"
  connect_to = "192.0.2.1"
  user       = "branch"
  password   = var.ovpn_password
}
