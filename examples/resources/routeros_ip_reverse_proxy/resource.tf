# The service listens for all rules, and only while one is enabled.
resource "routeros_ip_service" "reverse_proxy" {
  numbers = "reverse-proxy"
  port    = 8443
  address = ["192.168.88.0/24"]
}

resource "routeros_ip_reverse_proxy" "app" {
  sni         = "app.example.com"
  certificate = "app.example.com"
  ip_address  = "192.168.88.10"
  port        = 8080

  depends_on = [routeros_ip_service.reverse_proxy]
}
