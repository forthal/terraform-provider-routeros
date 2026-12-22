resource "routeros_ip_arp" "printer" {
  address     = "192.168.88.20"
  mac_address = "02:00:00:00:00:20"
  interface   = "bridge"
  comment     = "printer"
}
