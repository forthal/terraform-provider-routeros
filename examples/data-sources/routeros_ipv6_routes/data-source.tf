# The default routes that are in use.
data "routeros_ipv6_routes" "default" {
  filter = {
    dst_address = "::/0"
    active      = true
  }
}
