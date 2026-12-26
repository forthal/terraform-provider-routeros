variable "smb_password" {
  type      = string
  sensitive = true
}

resource "routeros_ip_smb_users" "backup" {
  name      = "backup"
  password  = var.smb_password
  read_only = false
}

resource "routeros_ip_smb_shares" "backup" {
  name               = "backup"
  directory          = "backup"
  valid_users        = [routeros_ip_smb_users.backup.name]
  require_encryption = true
}
