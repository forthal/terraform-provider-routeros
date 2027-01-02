resource "routeros_interface_wireguard" "test_wg_interface" {
  name        = "test_wg_interface"
  listen_port = "13231"
}

# With Terraform 1.11 or OpenTofu 1.11, or newer: a key that is neither in the state nor in a plan.
# To change it, change the number, too.
variable "wireguard_private_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "routeros_interface_wireguard" "write_only" {
  name                   = "write_only"
  listen_port            = "13232"
  private_key_wo         = var.wireguard_private_key
  private_key_wo_version = 1
}
