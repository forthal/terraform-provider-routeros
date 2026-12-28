variable "ipsec_key" {
  type      = string
  sensitive = true
}

resource "routeros_ip_ipsec_peer" "branch" {
  name          = "branch"
  address       = "192.0.2.10/32"
  exchange_mode = "ike2"
}

resource "routeros_ip_ipsec_key_psk" "branch" {
  peer   = routeros_ip_ipsec_peer.branch.name
  key_id = "branch-office-2027"
  key    = var.ipsec_key # 256 hexadecimal digits or more, such as from "openssl rand -hex 128"
}
