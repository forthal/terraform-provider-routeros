resource "routeros_wifi_security" "security1" {
  name                 = "security1"
  authentication_types = ["wpa2-psk", "wpa3-psk"]
  ft                   = true
  ft_preserve_vlanid   = true
  passphrase           = "password"
}

# With Terraform 1.11 or OpenTofu 1.11, or newer: a passphrase that is neither in the state nor in a plan.
# To change it, change the number, too.
variable "wifi_passphrase" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "routeros_wifi_security" "write_only" {
  name                  = "security2"
  authentication_types  = ["wpa2-psk", "wpa3-psk"]
  passphrase_wo         = var.wifi_passphrase
  passphrase_wo_version = 1
}
