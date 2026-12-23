# Count the entries of a firewall address list.
data "routeros_api_command" "blocklist_size" {
  path  = "/ip/firewall/address-list"
  words = ["count-only", "?list=blocklist"]
}

output "blocklist_size" {
  # Terraform hides the result, as some menus hold secrets. This one does not.
  value = nonsensitive(tonumber(data.routeros_api_command.blocklist_size.result[0]["ret"]))
}

# Names and addresses of the OSPF neighbors, a menu with no data source of its own.
data "routeros_api_command" "ospf_neighbors" {
  path  = "/routing/ospf/neighbor"
  words = [".proplist=address,router-id,state"]
}

# Interfaces that are either bridges or VLANs (query words, as in the API).
data "routeros_api_command" "bridges_and_vlans" {
  path  = "/interface"
  words = ["?type=bridge", "?type=vlan", "?#|"]
}
