# routeros_move_items (Resource)
Puts items of a menu whose order matters, such as firewall rules, in the order of a list, and shows in
the plan when the router has another one.

- **What is moved.** Only the listed items, and only those that are out of order. The others are left alone and keep
  their order. They may also be between the listed ones: that is no difference.
- **Where to.** `place_before` puts the list before an item that is not in it, `place_after` behind one. Without
  either, the last element of the list stays where it is, and the others go before it. When Terraform replaces the item
  that is named there, the new one is at the end of the menu: with `place_after` the list follows it there, also behind
  a last rule that drops the rest. So use `place_before` with that last rule where you can.
- **One list for rules that depend on each other.** Do not name an item of another `routeros_move_items` in `place_before`
  or `place_after`: Terraform puts both lists in order in any sequence, so that item can move away again, and a second apply
  is needed. Put the items in one list instead.
- **What a plan shows.** Terraform reads the order from the router. If somebody has moved a listed item, the plan shows
  the other order, or `place_before` or `place_after` as a new value, and the apply moves it back.
- **What an apply checks.** Before it moves anything: that all items exist and none is dynamic. RouterOS would move the
  list to the end of the menu, behind a last rule that drops the rest, if the item to place it before does not exist.
  Afterwards: that the router has the order of the configuration. If not, the apply fails. If the item that others are
  moved before is removed at that moment, RouterOS puts them at the end of the menu, and the apply moves them back.
- **While it moves.** RouterOS moves one item after another, and the firewall may use the rules in between. As few items
  as possible are moved, each once and directly to its place: first those that go up, the first of the list first, then
  those that go down, the last of the list first. Two items that are in the right order stay so all the time. So a new
  rule that accepts something is never ahead of a listed rule that has to come before it. If there is a choice, fewer
  items go up past one that is not listed.
- **With `safe_mode`** the moves are checked and undone like any other change, and up to about 50 items share a check. A longer
  list can stay partly in order after an error; the next apply goes on from there.

Destroying the resource moves nothing. There is no import: creating it for items that are in order already changes
nothing on the router.

## Example Usage
```terraform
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
```

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `sequence` (List of String) List identifiers in the required sequence. Without ```place_before``` and ```place_after``` the last element is the one that stays where it is, and the others are placed before it; with fewer than two elements there is then nothing to move. An item cannot be in it twice.

### Optional

- `place_after` (String) The ```id``` of the item after which the ```sequence``` is placed. This item itself is not moved, and must not be in the ```sequence```.
- `place_before` (String) The ```id``` of the item before which the ```sequence``` is placed, such as a last rule that drops the rest. This item itself is not moved, and must not be in the ```sequence```.
- `resource_name` (String) Resource name in the notation ```routeros_ip_firewall_filter```.
- `resource_path` (String) URL path of the resource in the notation ```/ip/firewall/filter```.

### Read-Only

- `id` (String) The ID of this resource.


