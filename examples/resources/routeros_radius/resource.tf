resource "routeros_radius" "user_manager" {
  address = "127.0.0.1"
  service = ["ppp", "login"]
}

# With Terraform 1.11 or OpenTofu 1.11, or newer: a secret that is neither in the state nor in a plan.
# To change it, change the number, too.
variable "radius_secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "routeros_radius" "write_only" {
  address           = "192.0.2.10"
  service           = ["hotspot"]
  secret_wo         = var.radius_secret
  secret_wo_version = 1
}
