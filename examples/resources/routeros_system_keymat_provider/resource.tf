variable "hkdf_secret" {
  type        = string
  sensitive   = true
  description = "64 hexadecimal digits or more"
}

resource "routeros_system_keymat_provider" "hkdf" {
  name        = "hkdf1"
  type        = "hkdf"
  key_size    = 256
  hkdf_hash   = "sha256"
  hkdf_secret = var.hkdf_secret
}

resource "routeros_system_keymat_provider" "qkd" {
  name            = "qkd1"
  type            = "qkd"
  key_size        = 256
  qkd_address     = "192.168.88.2"
  qkd_kme_id      = "kme1"
  qkd_peer_sae_id = "sae1"
  qkd_certificate = "client-cert"
  qkd_cache_size  = 8
}
