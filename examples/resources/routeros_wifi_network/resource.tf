variable "passphrase" {
  type      = string
  sensitive = true
}

variable "guest_passphrase" {
  type      = string
  sensitive = true
}

resource "routeros_wifi_network" "home" {
  comment                       = "Home"
  ssid                          = "Home"
  labels                        = ["2ghz", "5ghz"]
  security_authentication_types = ["wpa2-psk", "wpa3-psk"]
  security_passphrase           = var.passphrase
  datapath_bridge               = "bridge"
}

# Guests: a VLAN of their own, and no traffic between them.
resource "routeros_wifi_network" "guests" {
  comment                       = "Guests"
  ssid                          = "Guests"
  labels                        = ["5ghz"]
  security_authentication_types = ["wpa3-psk"]
  security_passphrase           = var.guest_passphrase
  datapath_bridge               = "bridge"
  datapath_vlan_id              = "20"
  datapath_client_isolation     = true
}
