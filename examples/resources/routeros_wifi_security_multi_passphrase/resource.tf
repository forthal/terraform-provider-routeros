variable "wifi_passphrase" {
  type      = string
  sensitive = true
}

resource "routeros_wifi_security_multi_passphrase" "test" {
  comment    = "guests"
  group      = "gr-123"
  passphrase = var.wifi_passphrase
}
