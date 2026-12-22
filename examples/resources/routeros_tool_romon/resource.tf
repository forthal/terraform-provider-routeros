variable "romon_secret" {
  type      = string
  sensitive = true
}

resource "routeros_tool_romon" "romon" {
  enabled = true
  secrets = [var.romon_secret]
}
