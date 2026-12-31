variable "ldp_key" {
  type      = string
  sensitive = true
}

resource "routeros_mpls_ldp_neighbor" "branch" {
  transport     = "10.255.255.4"
  send_targeted = true
  tcp_md5_key   = var.ldp_key
}
