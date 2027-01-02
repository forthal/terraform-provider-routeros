resource "routeros_interface_wireguard" "test_wg_interface" {
  name        = "test_wg_interface"
  listen_port = "13231"
}

resource "routeros_interface_wireguard_peer" "wg_peer" {
  name       = "branch"
  interface  = routeros_interface_wireguard.test_wg_interface.name
  public_key = "MY_BASE_64_PUBLIC_KEY"
  allowed_address = [
    "192.168.0.0/16",
    "172.16.0.0/12",
    "10.0.0.0/8",
  ]
}

# RouterOS generates the keys once, and the public key belongs to the private one.
resource "routeros_interface_wireguard_peer" "phone" {
  interface       = routeros_interface_wireguard.test_wg_interface.name
  private_key     = "auto"
  preshared_key   = "auto"
  allowed_address = ["192.168.99.2/32"]
}

# With Terraform 1.11 or OpenTofu 1.11, or newer: a key that is neither in the state nor in a plan.
# To change it, change the number, too.
variable "wireguard_preshared_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "routeros_interface_wireguard_peer" "write_only" {
  name                     = "office"
  interface                = routeros_interface_wireguard.test_wg_interface.name
  public_key               = "MY_BASE_64_PUBLIC_KEY"
  preshared_key_wo         = var.wireguard_preshared_key
  preshared_key_wo_version = 1
  allowed_address          = ["192.168.98.0/24"]
}
