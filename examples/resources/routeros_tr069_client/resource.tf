variable "acs_password" {
  type      = string
  sensitive = true
}

variable "connection_request_password" {
  type      = string
  sensitive = true
}

resource "routeros_tr069_client" "client" {
  enabled  = true
  acs_url  = "https://acs.example.com/"
  username = "router"
  password = var.acs_password

  # Without these two, everybody who reaches the port can make the router connect.
  connection_request_username = "acs"
  connection_request_password = var.connection_request_password
}
