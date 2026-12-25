resource "routeros_system_ntp_client_servers" "first" {
  address = "0.pool.ntp.org"
}

resource "routeros_system_ntp_client_servers" "second" {
  address  = "1.pool.ntp.org"
  min_poll = 6
  max_poll = 12
}
