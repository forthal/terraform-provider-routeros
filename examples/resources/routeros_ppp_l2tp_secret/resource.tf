variable "l2tp_secret" {
  type      = string
  sensitive = true
}

resource "routeros_ppp_l2tp_secret" "branch" {
  address = "192.0.2.10/32"
  secret  = var.l2tp_secret
}
