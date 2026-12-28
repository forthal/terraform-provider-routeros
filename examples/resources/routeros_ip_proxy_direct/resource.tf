# The servers of the company, without the archive, which goes through the parent proxy.
resource "routeros_ip_proxy_direct" "archive" {
  action   = "deny"
  dst_host = "archive.example.com"
}

resource "routeros_ip_proxy_direct" "company" {
  action   = "allow"
  dst_host = "*.example.com"
}

resource "routeros_move_items" "proxy_direct" {
  resource_path = "/ip/proxy/direct"
  sequence = [
    routeros_ip_proxy_direct.archive.id,
    routeros_ip_proxy_direct.company.id,
  ]
}
