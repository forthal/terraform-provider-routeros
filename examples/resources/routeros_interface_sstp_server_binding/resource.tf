resource "routeros_interface_sstp_server_binding" "branch" {
  name = "sstp-branch"
  user = "branch"
}
