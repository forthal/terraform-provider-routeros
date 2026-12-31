# A folder in memory, which is empty after a restart.
resource "routeros_disk" "scratch" {
  type           = "tmpfs"
  slot           = "scratch"
  tmpfs_max_size = 67108864
}

variable "nas_password" {
  type      = string
  sensitive = true
}

# A folder of a file server.
resource "routeros_disk" "backup" {
  type           = "smb"
  slot           = "nas"
  smb_address    = "192.0.2.10"
  smb_share      = "backup"
  smb_user       = "router"
  smb_password   = var.nas_password
  smb_encryption = true
}
