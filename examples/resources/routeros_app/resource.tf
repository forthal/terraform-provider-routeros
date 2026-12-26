variable "admin_password" {
  type      = string
  sensitive = true
}

# The name is in the YAML text. A new app is off: disabled = false loads the image and starts it.
resource "routeros_app" "code_server" {
  network   = "internal"
  use_https = false
  disabled  = false

  # Refuses a plan that would delete the data of the app: a destroy, or a change of yaml.
  lifecycle {
    prevent_destroy = true
  }

  yaml = yamlencode({
    name  = "code-server"
    descr = "An editor in the browser"
    services = {
      code-server = {
        image       = "docker.io/linuxserver/code-server:latest"
        environment = { PASSWORD = var.admin_password }
        volumes     = ["config:/config"]
        ports       = ["8443:8443:web"]
      }
    }
  })
}
