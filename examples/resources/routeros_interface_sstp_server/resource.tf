resource "routeros_interface_sstp_server" "server" {
  enabled        = true
  authentication = ["mschap2"]
  port           = "443"
}
