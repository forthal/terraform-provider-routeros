variable "sstp_password" {
  type      = string
  sensitive = true
}

resource "routeros_interface_sstp_client" "office" {
  name       = "sstp-office"
  connect_to = "192.0.2.1"
  user       = "branch"
  password   = var.sstp_password
}
