resource "routeros_system_clock" "clock" {
  time_zone_name = "manual"
}

resource "routeros_system_clock_manual" "zone" {
  time_zone = "+01:00"

  # The summer time of one year. RouterOS does not repeat it.
  dst_delta = "+01:00"
  dst_start = "2027-03-28 02:00:00"
  dst_end   = "2027-10-31 03:00:00"
}
