resource "routeros_tool_graphing" "graphing" {
  store_every  = "hour"
  page_refresh = "60"
}
