variable "zerotier_identity" {
  type      = string
  sensitive = true
}

variable "zerotier_network_id" {
  type = string
}

resource "routeros_zerotier" "zt1" {
  comment    = "ZeroTier Central"
  identity   = var.zerotier_identity
  interfaces = ["all"]
  name       = "zt1"
}

resource "routeros_zerotier_interface" "zerotier1" {
  allow_default = false
  allow_global  = false
  allow_managed = false
  instance      = routeros_zerotier.zt1.name
  name          = "zerotier1"
  network       = var.zerotier_network_id
}
