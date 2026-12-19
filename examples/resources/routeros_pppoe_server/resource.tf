resource "routeros_pppoe_server" "server" {
  interface            = "ether2"
  service_name         = "isp"
  default_profile      = "default"
  authentication       = ["chap", "mschap2"]
  one_session_per_host = true
}
