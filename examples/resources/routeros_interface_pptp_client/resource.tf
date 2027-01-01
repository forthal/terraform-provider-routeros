variable "pptp_password" {
  type      = string
  sensitive = true
}

resource "routeros_interface_pptp_client" "old_office" {
  name       = "pptp-old-office"
  connect_to = "192.0.2.1"
  user       = "router"
  password   = var.pptp_password
  allow      = ["mschap2"]
  disabled   = false
}
