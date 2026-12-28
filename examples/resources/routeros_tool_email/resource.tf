variable "smtp_password" {
  type      = string
  sensitive = true
}

resource "routeros_tool_email" "email" {
  server   = "smtp.example.com"
  port     = "25"
  tls      = "starttls"
  from     = "router@example.com"
  user     = "router"
  password = var.smtp_password
}
