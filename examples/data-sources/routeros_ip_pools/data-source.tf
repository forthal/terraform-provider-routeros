data "routeros_ip_pools" "dhcp" {
  filter = { name = "dhcp" }
}

# How many addresses of the pool are left.
output "available" {
  value = one(data.routeros_ip_pools.dhcp.pools).available
}
