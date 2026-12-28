# The options for a boot server and its file.
data "routeros_ip_dhcp_server_options" "boot" {
  match {
    property = "code"
    values   = ["66", "67"]
  }
}
