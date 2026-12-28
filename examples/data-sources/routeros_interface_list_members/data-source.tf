# The interfaces of a list.
data "routeros_interface_list_members" "lan" {
  filter = { list = "LAN" }
}

output "interfaces" {
  value = data.routeros_interface_list_members.lan.members[*].interface
}
