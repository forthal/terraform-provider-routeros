variable "smb_password" {
  type      = string
  sensitive = true
}

resource "routeros_ip_smb_users" "backup" {
  name      = "backup"
  password  = var.smb_password
  read_only = false
}
