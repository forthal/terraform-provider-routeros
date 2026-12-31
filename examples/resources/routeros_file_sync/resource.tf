variable "backup_password" {
  type      = string
  sensitive = true
}

resource "routeros_file_sync" "backup" {
  mode           = "upload"
  local_path     = "backup"
  remote_address = "192.0.2.11"
  remote_path    = "backup-of-router-a"
  user           = "backup"
  password       = var.backup_password
}
