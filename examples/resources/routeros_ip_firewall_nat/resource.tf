resource "routeros_ip_firewall_nat" "rule" {
  comment       = "masquerade"
  action        = "masquerade"
  chain         = "srcnat"
  out_interface = "ether16"
}