resource "routeros_interface_pptp_server" "server" {
  enabled        = true
  authentication = ["mschap2"]
}
