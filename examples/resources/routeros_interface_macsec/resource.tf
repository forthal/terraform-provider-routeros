variable "macsec_cak" {
  type      = string
  sensitive = true
}

resource "routeros_interface_macsec" "uplink" {
  name      = "macsec-uplink"
  interface = "ether2"
  cak       = var.macsec_cak
  ckn       = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
}
