# A certificate that is not signed serves as the template.
resource "routeros_system_certificate" "template" {
  name        = "ra-template"
  common_name = "ra.example.com"
}

variable "scep_challenge" {
  type      = string
  sensitive = true
}

resource "routeros_certificate_scep_server_ra" "ra" {
  name               = "ra"
  server_url         = "http://ca.example.com/scep"
  template           = routeros_system_certificate.template.name
  challenge_password = var.scep_challenge
  ra_path            = "/scep/ra"
}
