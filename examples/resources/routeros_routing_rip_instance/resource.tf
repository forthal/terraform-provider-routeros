# Only networks of the LAN are advertised: "connected" is also the network of the provider.
resource "routeros_routing_filter_rule" "lan" {
  chain = "rip-out"
  rule  = "if (dst in 192.168.0.0/16) { accept }"
}

resource "routeros_routing_rip_instance" "lan" {
  name             = "rip-lan"
  redistribute     = ["connected"]
  out_filter_chain = routeros_routing_filter_rule.lan.chain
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
