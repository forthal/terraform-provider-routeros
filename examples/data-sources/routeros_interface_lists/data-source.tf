data "routeros_interface_lists" "all" {}

output "names" {
  value = data.routeros_interface_lists.all.lists[*].name
}
