terraform {
  required_providers {
    routeros = {
      source = "forthal/routeros"
    }
  }
}

provider "routeros" {
  hosturl  = "https://router.local" # env ROS_HOSTURL or MIKROTIK_HOST
  username = "admin"                # env ROS_USERNAME or MIKROTIK_USER
  password = ""                     # env ROS_PASSWORD or MIKROTIK_PASSWORD

  # How to check the certificate of the router; without any of the three, the system's authorities have to know it.
  ca_certificate = "/path/to/ca/certificate.pem" # env ROS_CA_CERTIFICATE or MIKROTIK_CA_CERTIFICATE
  # tls_fingerprint = "9f86d081..."              # env ROS_TLS_FINGERPRINT
  # insecure        = true                       # no check, env ROS_INSECURE or MIKROTIK_INSECURE
}

resource "routeros_interface_gre" "gre_hq" {
  name           = "gre-hq-1"
  remote_address = "10.77.3.26"
  disabled       = true
}
