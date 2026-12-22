resource "routeros_system_certificate_settings" "settings" {
  builtin_trust_store = ["default"]
  crl_download        = true
  crl_store           = "ram"
}
