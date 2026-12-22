---
page_title: "Upgrading to 2.8"
subcategory: ""
---

# Upgrading to 2.8

Release 2.8 gives more attributes the type RouterOS has. Some configurations
written for 2.7.0 and earlier need a change:

1. [The matchers of the firewall are lists](#1-firewall-matchers-are-lists).
2. [Yes/no attributes of five resources are bools](#2-yesno-attributes-are-bools).
3. [Attributes RouterOS cannot do without are required](#3-required-attributes).

Coming from 2.6.0 or earlier, also read the notes of 2.7.0 in the
[changelog](https://github.com/forthal/terraform-provider-routeros/blob/main/CHANGELOG.md):
it made the lists outside the firewall real lists.

## How to upgrade

1. Back up the state. Release 2.8 upgrades it, and 2.7.0 cannot read it
   afterwards.
2. Run `terraform init -upgrade`, then `terraform validate`. It reports
   almost everything below, with the line to change. What it cannot see is a
   wrong `!` in [`hotspot`](#hotspot-keeps-each--where-it-is) and a
   [comparison with a text](#where-the-value-is-read).
3. Run `terraform plan`. With the configuration changed as below, it shows no
   changes: the state is upgraded without touching the router. If it shows
   some, see [what to check](#what-to-check-in-the-first-plan) before you
   apply.

## 1. Firewall matchers are lists

Write each value as an element of its own, and an empty string as `[]`.

```terraform
# before
resource "routeros_ip_firewall_filter" "web" {
  chain    = "forward"
  action   = "accept"
  protocol = "tcp"
  dst_port = "80,443"
  time     = "8h-16h,mon,tue"
}
```

```terraform
# after
resource "routeros_ip_firewall_filter" "web" {
  chain    = "forward"
  action   = "accept"
  protocol = "tcp"
  dst_port = ["80", "443"]
  time     = ["8h-16h", "mon", "tue"]
}
```

| Attribute | Resources |
|---|---|
| `dst_address_type`, `dst_port`, `port`, `src_address_type`, `src_port`, `time` | `routeros_ip_firewall_filter`, `_mangle`, `_nat`, `_raw`; `routeros_ipv6_firewall_filter`, `_mangle`, `_nat` |
| `connection_state` | `routeros_ip_firewall_filter`, `_mangle`; `routeros_ipv6_firewall_filter`, `_mangle` |
| `connection_nat_state` | `routeros_ip_firewall_filter`, `_mangle`; `routeros_ipv6_firewall_mangle` |
| `hotspot` | `routeros_ip_firewall_filter`, `_mangle`, `_nat`, `_raw` |
| `headers` | `routeros_ipv6_firewall_filter` |
| `dst_port` | `routeros_ip_hotspot_walled_garden` |
| `time` | `routeros_queue_simple` |

The same goes for the older names `routeros_firewall_filter`,
`routeros_firewall_mangle` and `routeros_firewall_nat`.

### Negated matchers have a `!` on every value

RouterOS has one `!` for the whole matcher. In a configuration it is on every
value, and `terraform validate` refuses a mix.

```terraform
# before
connection_state = "!established,related"
```

```terraform
# after
connection_state = ["!established", "!related"]
```

### `hotspot` keeps each `!` where it is

In `hotspot` a `!` belongs to its own value only. Do not add it to the other
values: that is another rule, and `terraform validate` accepts it.

```terraform
# before
hotspot = "!auth,from-client"
```

```terraform
# after
hotspot = ["!auth", "from-client"]
```

### `headers` needs its match mode

RouterOS has one mode for all the headers, `exact` or `contains`. Write it on
the last one. Without a mode there is a warning: a rule keeps the mode it has
on the router, and the plan does not show which one that is.

```terraform
# before
headers = "hop,dst:contains"
```

```terraform
# after
headers = ["hop", "dst:contains"]
```

To find the current mode, look at the rule in the state or on the router:

```shell
terraform state show routeros_ipv6_firewall_filter.example
```

```routeros
/ipv6 firewall filter print detail where headers
```

`headers=hop,dst:contains` has the mode `contains`. A rule shown without a
mode has none, and the warning stays until you choose one.

### Variables

A variable of the type `string` for one of these attributes becomes a
`set(string)`, or a `list(string)` for `headers`, where the last value has the
mode.

```terraform
# before
variable "ports" {
  type    = string
  default = "80,443"
}
```

```terraform
# after
variable "ports" {
  type    = set(string)
  default = ["80", "443"]
}
```

To keep a text such as `"!80,443"` as the input, convert it:

```terraform
locals {
  negated = startswith(var.ports, "!")
  ports = var.ports == "" ? [] : [
    for v in split(",", trimprefix(var.ports, "!")) : local.negated ? "!${v}" : v
  ]
}
```

### Data sources still return text

`routeros_ip_firewall` and `routeros_ipv6_firewall` return a matcher as
RouterOS writes it, `"!established,related"`. `split()` alone makes
`["!established", "related"]` of it, which is a mix and is refused. Use the
conversion above, with the attribute of the data source instead of
`var.ports`. For `hotspot`, `split()` alone is right.

### `join()` on a negated list

`join(",", ...)` on one of these attributes gives `"!80,!443"`, which is not
how RouterOS writes it. To get `"!80,443"`, for a script for example:

```terraform
locals {
  ports   = routeros_ip_firewall_filter.web.dst_port
  negated = anytrue([for v in local.ports : startswith(v, "!")])
  text    = "${local.negated ? "!" : ""}${join(",", [for v in local.ports : trimprefix(v, "!")])}"
}
```

### Values that are refused now

2.7.0 and earlier accepted these:

- Ports that RouterOS writes in another form, such as `"80-80"`, `"0x50"` and
  `"080"`. Write the plain number, `"80"`.
- Port `"0"` in `dst_port` of `routeros_ip_hotspot_walled_garden`, which
  RouterOS ignores. A range from 0 is fine.
- `"broadcast"` in `dst_address_type` and `src_address_type` of the IPv6
  rules, and `"blackhole"` in `dst_address_type` of
  `routeros_ipv6_firewall_mangle`. RouterOS has neither for IPv6.
- `time` with days but no hours, hours but no day, or two ranges of hours,
  and `headers` with a mode before the last value. RouterOS refuses them too.

## 2. Yes/no attributes are bools

Write `true` or `false` without quotes.

```terraform
# before
resource "routeros_ip_cloud" "cloud" {
  update_time = "no"
}
```

```terraform
# after
resource "routeros_ip_cloud" "cloud" {
  update_time = false
}
```

| Resource | Attributes |
|---|---|
| `routeros_ip_cloud` | `update_time` |
| `routeros_ip_firewall_connection_tracking` | `loose_tcp_tracking` |
| `routeros_ip_traffic_flow_ipfix` | all, except `nat_src_address6` and `nat_dst_address6`, which were bools already |
| `routeros_interface_ethernet_switch_crs_ingress_vlan_translation` | `pcp_propagation`, `sa_learning` |
| `routeros_interface_ethernet_switch_crs_egress_vlan_translation` | `pcp_propagation` |

| The configuration has | What to do |
|---|---|
| `true`, `false`, `"true"`, `"false"` | nothing: they are the same to Terraform |
| `"yes"`, `"no"` | write `true`, `false`; also in the default or the value of a variable |
| `""` | remove the line |
| nothing | nothing: the router keeps the value it has |

Removing `true` or `false` from the configuration does not change the router:
it keeps the last value, and the plan shows no change. This goes for all of
these attributes, so also for each field of `routeros_ip_traffic_flow_ipfix`.
To turn one off, write `false`.

`fragment` of the IPv4 firewall rules does not change: it is a string that
takes `true` and `false`, and `"yes"` and `"no"` keep working. A rule without
it matches both fragments and whole packets, and removing it unsets it on the
router.

### Where the value is read

An output or an expression that reads one of these attributes gets a bool
instead of a text. A comparison with a text is false now, and Terraform does
not report it:

```terraform
# before
locals {
  clock_from_cloud = routeros_ip_cloud.cloud.update_time == "true"
}
```

```terraform
# after
locals {
  clock_from_cloud = routeros_ip_cloud.cloud.update_time
}
```

## 3. Required attributes

RouterOS refuses to add these items without the attributes below, so an item
that Terraform created had them in its configuration. The change is for items
whose configuration leaves one out: imported ones, or ones it was removed from
later.

```terraform
# before: an imported VLAN
resource "routeros_interface_vlan" "guests" {
  name      = "guests"
  interface = "bridge"
}
```

```terraform
# after
resource "routeros_interface_vlan" "guests" {
  name      = "guests"
  interface = "bridge"
  vlan_id   = 20
}
```

| Resource | Required now |
|---|---|
| `routeros_interface_eoip`, `routeros_interface_gre`, `routeros_interface_gre6`, `routeros_interface_ipip` | `remote_address` |
| `routeros_interface_ethernet_switch_vlan` | `vlan_id` |
| `routeros_interface_l2tp_client` | `connect_to`, `user` |
| `routeros_interface_lte_apn` | `apn` |
| `routeros_interface_ovpn_server` | `user` |
| `routeros_interface_pppoe_server` | `service`, `user` |
| `routeros_interface_vlan` | `vlan_id` |
| `routeros_interface_vxlan` | `vni` |
| `routeros_interface_vxlan_vteps` | `remote_ip` |
| `routeros_ip_dhcp_server_option_matcher` | `matching_type`, `server`, `value` |
| `routeros_ip_nat_pmp_interfaces`, `routeros_ip_upnp_interfaces` | `type` |
| `routeros_ip_traffic_flow_target` | `dst_address` |
| `routeros_routing_bgp_vpn` | `instance`, `label_allocation_policy`, `vrf` |
| `routeros_routing_ospf_area_range` | `prefix` |
| `routeros_wifi_security_multi_passphrase` | `passphrase` |

Write the value the item has. `terraform state show` prints it, except for a
passphrase, which it hides. Some values look unusual but are right:

- An empty text stays an empty text: `user = ""`, `service = ""`, `apn = ""`
  or `prefix = ""`.
- `server = "all"` for a DHCP matcher of all servers, and
  `remote_address = "::"` for a GRE6 tunnel without a fixed remote end. The
  state of 2.7.0 shows both as empty.
- `remote_address` of a tunnel can be a DNS name, which 2.7.0 refused.

A **new** `routeros_routing_bgp_connection` needs an `instance` on RouterOS
7.20 and later, and the plan says so. A connection that exists can leave it
out.

## What to check in the first plan

| The plan shows | What it means |
|---|---|
| `No changes` | done |
| a firewall matcher that changes | the new list is not the old value: compare each `!` with the value in the old configuration |
| the warning `headers has no match mode` | add [the mode the rule has](#headers-needs-its-match-mode) |
| a required attribute that changes | the value differs from the one on the router: write the router's value |
| an item to destroy and create | stop: nothing in this release needs that |
