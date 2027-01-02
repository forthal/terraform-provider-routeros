resource "routeros_ppp_secret" "test" {
  name     = "user-test"
  password = "123"
  profile  = "default"
}

# With Terraform 1.11 or OpenTofu 1.11, or newer: a password that is neither in the state nor in a plan.
# To change it, change the number, too.
variable "ppp_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "routeros_ppp_secret" "write_only" {
  name                = "user-write-only"
  password_wo         = var.ppp_password
  password_wo_version = 1
}
