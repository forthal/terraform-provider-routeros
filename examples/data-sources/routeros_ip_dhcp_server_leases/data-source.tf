data "routeros_ip_dhcp_server_leases" "data" {}

# The bound leases of two servers.
data "routeros_ip_dhcp_server_leases" "bound" {
  match {
    property = "server"
    values   = ["lan", "guests"]
  }

  match {
    property = "status"
    values   = ["bound"]
  }
}
