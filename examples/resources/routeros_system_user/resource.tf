resource "routeros_system_user" "test" {
  name     = "test-user-1"
  address  = ["0.0.0.0/0"]
  group    = "read"
  password = "secret"
  comment  = "Test User"
}

# With Terraform 1.11 or OpenTofu 1.11, or newer: a password that is neither in the state nor in a plan.
# To change it, change the number, too.
variable "user_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "routeros_system_user" "write_only" {
  name                = "test-user-2"
  group               = "read"
  password_wo         = var.user_password
  password_wo_version = 1
}
