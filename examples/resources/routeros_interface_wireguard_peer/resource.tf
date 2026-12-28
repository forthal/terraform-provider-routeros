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
