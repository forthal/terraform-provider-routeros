variable "ldp_key" {
  type      = string
  sensitive = true
}

resource "routeros_mpls_ldp" "core" {
  afi                 = ["ip"]
  lsr_id              = "10.255.255.1"
  transport_addresses = ["10.255.255.1"]
  tcp_md5_key         = var.ldp_key
}

resource "routeros_mpls_ldp_interface" "core" {
  interface = "ether2"
}
