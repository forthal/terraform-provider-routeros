variable "zerotier_identity" {
  type      = string
  sensitive = true
}

resource "routeros_zerotier" "zt1" {
  comment    = "ZeroTier Central"
  identity   = var.zerotier_identity
  interfaces = ["all"]
  name       = "zt1"
}
