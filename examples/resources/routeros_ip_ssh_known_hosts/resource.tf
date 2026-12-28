# The text of the .pub file of the server, such as /etc/ssh/ssh_host_ed25519_key.pub.
variable "server_host_key" {
  type = string
}

resource "routeros_ip_ssh_known_hosts" "server" {
  host = "192.0.2.22"
  key  = var.server_host_key
}
