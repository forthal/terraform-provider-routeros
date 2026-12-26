# WebFig and the graphs over HTTPS only. A provider with an http:// address needs rest_plain.
resource "routeros_ip_service_webserver" "webserver" {
  graphs_plain = false
  index_plain  = false
  webfig_plain = false
}
