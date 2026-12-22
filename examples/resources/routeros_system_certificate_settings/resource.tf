resource "routeros_system_certificate_settings" "settings" {
  builtin_trust_store = ["fetch", "dns"]
  crl_download        = true
  crl_store           = "ram"
  crl_use             = true
}
