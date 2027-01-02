resource "routeros_mpls_ldp" "core" {
  afi                 = ["ip"]
  lsr_id              = "10.255.255.1"
  transport_addresses = ["10.255.255.1"]
}

resource "routeros_mpls_ldp_interface" "core" {
  interface = "ether2"
}

variable "ldp_key" {
  type      = string
  sensitive = true
}

# RouterOS 7.26 and later: instead of the one above, with a key for the connections to the neighbors.
resource "routeros_mpls_ldp" "signed" {
  afi                 = ["ip"]
  lsr_id              = "10.255.255.1"
  transport_addresses = ["10.255.255.1"]
  tcp_md5_key         = var.ldp_key
}
