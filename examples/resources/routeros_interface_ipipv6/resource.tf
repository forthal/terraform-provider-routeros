resource "routeros_interface_ipipv6" "tunnel" {
  name           = "ipipv6-tunnel1"
  local_address  = "2001:db8::2"
  remote_address = "2001:db8::1"
}
