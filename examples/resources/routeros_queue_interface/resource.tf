resource "routeros_queue_interface" "wan" {
  interface = "ether1"
  queue     = "ethernet-default"
}
