variable "ntp_key" {
  type      = string
  sensitive = true
}

resource "routeros_system_ntp_key" "key" {
  key_id  = 1
  key_val = var.ntp_key
}

resource "routeros_system_ntp_client_servers" "server" {
  address  = "192.0.2.123"
  auth_key = routeros_system_ntp_key.key.key_id
}
