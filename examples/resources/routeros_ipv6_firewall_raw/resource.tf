resource "routeros_ipv6_firewall_raw" "bogons" {
  chain            = "prerouting"
  action           = "drop"
  in_interface     = "ether1"
  src_address_list = "bogons"
}

resource "routeros_ipv6_firewall_raw" "dns" {
  chain    = "prerouting"
  action   = "notrack"
  protocol = "udp"
  dst_port = ["53"]

  depends_on = [routeros_ipv6_firewall_raw.bogons]
}
