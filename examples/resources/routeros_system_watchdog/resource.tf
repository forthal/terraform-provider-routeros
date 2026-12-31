# The router restarts each time this address does not answer, so take one that always does.
variable "watch_address" {
  type = string
}

resource "routeros_system_watchdog" "watchdog" {
  watch_address         = var.watch_address
  ping_start_after_boot = "10m"
  ping_timeout          = "2m"
}
