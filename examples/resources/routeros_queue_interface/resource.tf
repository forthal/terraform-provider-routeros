resource "routeros_queue_type" "codel" {
  name = "codel"
  kind = "fq-codel"
}

resource "routeros_queue_interface" "wan" {
  interface = "ether1"
  queue     = routeros_queue_type.codel.name
}
