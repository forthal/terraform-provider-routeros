resource "routeros_ip_dhcp_server_alert" "alert" {
  interface    = "bridge"
  valid_server = ["02:00:00:00:00:01"]
}
