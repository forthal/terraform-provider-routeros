resource "routeros_ip_firewall_raw" "rule" {
  comment     = "web server"
  action      = "accept"
  chain       = "prerouting"
  src_address = "10.0.0.1"
  dst_address = "10.0.1.1"
  dst_port    = ["443"]
  protocol    = "tcp"
}
