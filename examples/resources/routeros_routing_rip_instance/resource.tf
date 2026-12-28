resource "routeros_routing_rip_instance" "lan" {
  name              = "rip-lan"
  redistribute      = ["connected"]
  originate_default = "if-installed"
}

resource "routeros_routing_rip_keys" "lan" {
  chain  = "rip-lan"
  key_id = 1
  key    = var.rip_key
}

resource "routeros_routing_rip_interface_template" "lan" {
  instance   = routeros_routing_rip_instance.lan.name
  interfaces = ["bridge"]
  key_chain  = routeros_routing_rip_keys.lan.chain
}

variable "rip_key" {
  type      = string
  sensitive = true
}
