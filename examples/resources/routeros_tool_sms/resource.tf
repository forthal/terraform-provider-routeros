variable "sms_secret" {
  type      = string
  sensitive = true
}

variable "sim_pin" {
  type      = string
  sensitive = true
}

# A message ":cmd <secret> script reboot" from this number runs the script reboot.
resource "routeros_tool_sms" "sms" {
  port            = "lte1"
  receive_enabled = true
  allowed_number  = ["+447700900001"]
  secret          = var.sms_secret
  sim_pin         = var.sim_pin
}
