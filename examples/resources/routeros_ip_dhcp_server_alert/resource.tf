# A new alert may be off: disabled = false turns it on.
resource "routeros_ip_dhcp_server_alert" "lan" {
  interface    = "bridge"
  valid_server = ["02:00:00:00:00:01"]
  on_alert     = ":log error \"another DHCP server answers on the bridge\""
  disabled     = false
}
