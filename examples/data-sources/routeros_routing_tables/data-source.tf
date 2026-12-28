data "routeros_routing_tables" "all" {}

output "names" {
  value = data.routeros_routing_tables.all.tables[*].name
}
