resource "routeros_ipv6_firewall_nat" "rule" {
  comment       = "masquerade"
  action        = "masquerade"
  chain         = "srcnat"
  out_interface = "ether16"
}