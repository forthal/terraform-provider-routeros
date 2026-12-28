variable "rip_key" {
  type      = string
  sensitive = true
}

resource "routeros_routing_rip_keys" "lan" {
  chain  = "rip-lan"
  key_id = 1
  key    = var.rip_key
}
