resource "routeros_mpls_ldp_neighbor" "branch" {
  transport     = "10.255.255.4"
  send_targeted = true
}

variable "ldp_key" {
  type      = string
  sensitive = true
}

# RouterOS 7.26 and later: a key for the connection to the neighbor.
resource "routeros_mpls_ldp_neighbor" "signed" {
  transport     = "10.255.255.5"
  send_targeted = true
  tcp_md5_key   = var.ldp_key
}
