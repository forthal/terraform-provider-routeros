resource "routeros_ip_proxy_access" "lan" {
  action      = "allow"
  src_address = "192.168.88.0/24"
}

# What no rule matches is allowed, so the last rule refuses the rest.
resource "routeros_ip_proxy_access" "rest" {
  action = "deny"

  depends_on = [routeros_ip_proxy_access.lan]
}

# The proxy listens on every address of the router, so the firewall lets in only the clients.
resource "routeros_ip_firewall_filter" "proxy" {
  chain             = "input"
  action            = "drop"
  protocol          = "tcp"
  dst_port          = ["8080"]
  in_interface_list = "!LAN"
}

resource "routeros_ip_proxy" "proxy" {
  enabled = true
  port    = [8080]

  # The proxy starts after its rules, and a destroy stops it before them.
  depends_on = [routeros_ip_proxy_access.rest, routeros_ip_firewall_filter.proxy]
}
