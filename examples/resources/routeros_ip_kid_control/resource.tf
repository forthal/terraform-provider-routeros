resource "routeros_ip_kid_control" "anna" {
  name       = "anna"
  mon        = ["7h-20h"]
  tue        = ["7h-20h"]
  wed        = ["7h-20h"]
  thu        = ["7h-20h"]
  fri        = ["7h-22h"]
  sat        = ["8h-22h"]
  sun        = ["8h-20h"]
  rate_limit = "10M"
}
