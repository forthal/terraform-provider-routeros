resource "routeros_ip_proxy_cache" "images" {
  action   = "allow"
  dst_host = "images.example.com"
}

# What no rule matches is kept, too, so the last rule excludes the rest.
resource "routeros_ip_proxy_cache" "rest" {
  action = "deny"
}

resource "routeros_move_items" "proxy_cache" {
  resource_path = "/ip/proxy/cache"
  sequence = [
    routeros_ip_proxy_cache.images.id,
    routeros_ip_proxy_cache.rest.id,
  ]
}
