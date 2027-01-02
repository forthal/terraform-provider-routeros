resource "routeros_ip_ipsec_mode_config" "test" {
  name      = "NordVPN"
  responder = false
}

resource "routeros_ip_ipsec_peer" "test" {
  address       = "lv20.nordvpn.com"
  exchange_mode = "ike2"
  name          = "NordVPN"
}

resource "routeros_ip_ipsec_identity" "test" {
  auth_method     = "eap"
  certificate     = []
  eap_methods     = ["eap-mschapv2"]
  generate_policy = "port-strict"
  mode_config     = routeros_ip_ipsec_mode_config.test.name
  peer            = routeros_ip_ipsec_peer.test.name
  username        = "support@mikrotik.com"
  password        = "secret"
}

# With Terraform 1.11 or OpenTofu 1.11, or newer: a pre-shared key that is neither in the state nor in a plan.
# To change it, change the number, too.
variable "ipsec_secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "routeros_ip_ipsec_peer" "office" {
  address       = "192.0.2.20/32"
  exchange_mode = "ike2"
  name          = "office"
}

resource "routeros_ip_ipsec_identity" "write_only" {
  auth_method       = "pre-shared-key"
  peer              = routeros_ip_ipsec_peer.office.name
  secret_wo         = var.ipsec_secret
  secret_wo_version = 1
}
