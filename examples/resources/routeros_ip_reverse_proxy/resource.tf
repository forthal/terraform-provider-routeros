resource "routeros_ip_reverse_proxy" "app" {
  sni         = "app.example.com"
  certificate = "app.example.com"
  ip_address  = "192.168.88.10"
  port        = 8080
}
