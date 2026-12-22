resource "routeros_ip_firewall_service_port" "sip" {
  name             = "sip"
  ports            = [5060, 5061]
  sip_direct_media = false
  sip_timeout      = "30m"
}

resource "routeros_ip_firewall_service_port" "disabled" {
  for_each = toset(["ftp", "h323", "pptp", "tftp"])
  name     = each.key
  disabled = true
}
