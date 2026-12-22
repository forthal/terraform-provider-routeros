resource "routeros_interface_l2tp_ether" "site_b" {
  name       = "l2tp-ether-site-b"
  connect_to = "192.0.2.1"
  circuit_id = "site-b"
  disabled   = false
}

# Without the control protocol: the IDs and cookies are set on both ends.
resource "routeros_interface_l2tp_ether" "site_c" {
  name              = "l2tp-ether-site-c"
  unmanaged_mode    = true
  connect_to        = "192.0.2.2"
  local_address     = "192.0.2.3"
  circuit_id        = "site-c"
  local_tunnel_id   = 10
  local_session_id  = 11
  remote_tunnel_id  = 20
  remote_session_id = 21
  disabled          = false
}
