# The firewall of a router, from the first rule to the last. The order of the
# lists is the order on the router: to add a rule, write it where it belongs.
# The names keep the rules apart, so that a new one does not replace the others.
locals {
  input = [
    { name = "accept established", action = "accept", connection_state = ["established", "related", "untracked"] },
    { name = "drop invalid", action = "drop", connection_state = ["invalid"] },
    { name = "accept ICMP", action = "accept", protocol = "icmp" },
    { name = "accept management", action = "accept", src_address = "192.168.88.0/24" },
  ]
  forward = [
    { name = "accept established", action = "accept", connection_state = ["established", "related", "untracked"] },
    { name = "drop invalid", action = "drop", connection_state = ["invalid"] },
    { name = "accept LAN", action = "accept", src_address = "192.168.88.0/24" },
    { name = "accept web server", action = "accept", dst_address = "192.168.90.10", protocol = "tcp", dst_port = ["443"] },
  ]
}

resource "routeros_ip_firewall_filter" "input" {
  for_each = { for rule in local.input : rule.name => rule }

  chain            = "input"
  comment          = each.key
  action           = each.value.action
  connection_state = try(each.value.connection_state, null)
  protocol         = try(each.value.protocol, null)
  src_address      = try(each.value.src_address, null)
}

resource "routeros_ip_firewall_filter" "forward" {
  for_each = { for rule in local.forward : rule.name => rule }

  chain            = "forward"
  comment          = each.key
  action           = each.value.action
  connection_state = try(each.value.connection_state, null)
  dst_address      = try(each.value.dst_address, null)
  dst_port         = try(each.value.dst_port, null)
  protocol         = try(each.value.protocol, null)
  src_address      = try(each.value.src_address, null)
}

# The last rules drop what no other rule accepts. depends_on is important:
# Terraform makes rules at the same time, and without it these could be on the
# router before the rule that lets you in.
resource "routeros_ip_firewall_filter" "input_drop" {
  chain      = "input"
  comment    = "drop the rest"
  action     = "drop"
  depends_on = [routeros_ip_firewall_filter.input]
}

resource "routeros_ip_firewall_filter" "forward_drop" {
  chain      = "forward"
  comment    = "drop the rest"
  action     = "drop"
  depends_on = [routeros_ip_firewall_filter.forward]
}

# RouterOS adds a rule at the end, so a later one comes after the last drop,
# where it does nothing until it is moved.
resource "routeros_move_items" "input" {
  resource_name = "routeros_ip_firewall_filter"
  sequence      = [for rule in local.input : routeros_ip_firewall_filter.input[rule.name].id]
  place_before  = routeros_ip_firewall_filter.input_drop.id
}

resource "routeros_move_items" "forward" {
  resource_name = "routeros_ip_firewall_filter"
  sequence      = [for rule in local.forward : routeros_ip_firewall_filter.forward[rule.name].id]
  place_before  = routeros_ip_firewall_filter.forward_drop.id
}

# Behind a rule that Terraform does not manage, such as one of the default
# configuration. Its comment has to fit one rule only.
data "routeros_ip_firewall" "default" {
  nat {
    filter = {
      comment = "defconf: masquerade"
    }
  }
}

resource "routeros_ip_firewall_nat" "web_server" {
  chain        = "dstnat"
  action       = "dst-nat"
  protocol     = "tcp"
  dst_port     = ["443"]
  in_interface = "ether1"
  to_addresses = "192.168.90.10"
}

resource "routeros_move_items" "nat" {
  resource_path = "/ip/firewall/nat"
  sequence      = [routeros_ip_firewall_nat.web_server.id]
  place_after   = data.routeros_ip_firewall.default.nat[0].id
}
