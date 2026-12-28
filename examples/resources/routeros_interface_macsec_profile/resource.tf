resource "routeros_interface_macsec_profile" "xpn" {
  name            = "xpn"
  ciphers         = ["aes-gcm-xpn-128", "aes-gcm-128"]
  server_priority = 5
}
