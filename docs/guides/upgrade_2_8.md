---
page_title: "Upgrading to 2.8"
subcategory: ""
---

# Upgrading to 2.8

Release 2.8 gives more attributes the type RouterOS has. Some configurations
written for 2.7.0 and earlier need a change:

- [The matchers of the firewall are lists](#firewall-lists).
- [Attributes of five resources that were "yes" or "no" are bools](#bools).
- [Attributes RouterOS cannot do without are required](#required-attributes).

## Older releases

Each of these releases asks for changes of its own. Read "BREAKING CHANGES"
in the
[changelog](https://github.com/forthal/terraform-provider-routeros/blob/main/CHANGELOG.md)
for every one you skip:

| Coming from | Also read |
|---|---|
| 2.6.0 | 2.7.0: the lists outside the firewall are lists |
| 2.5.0 | 2.6.0 too: the values of data source filters and import IDs |
| 2.4.0 or earlier | 2.5.0 too: `secondary_frequency`, `advertise_interval` and `interface` of `routeros_system_led` |

The first plan can then show an update that puts a list in the order of your
configuration: `mounts` of `routeros_container`, `dns_server` and
`wins_server` of `routeros_ppp_profile`, and, from 2.4.0 or earlier,
`advertise_interval` of `routeros_ip_hotspot_user_profile`. For `mounts` that
update **restarts the container** once. To avoid it, write the values in the
order the router has.

## How to upgrade

1. Back up the state, in every configuration and workspace. The first apply
   with 2.8 upgrades it, and 2.7.0 cannot read it afterwards. The file holds
   passwords and keys, so keep it out of the repository.

   ```shell
   terraform state pull > "before-2.8-$(terraform workspace show).tfstate"
   ```

   The name has the workspace in it, so that the backup of one workspace does
   not overwrite that of another.

2. Run `terraform init -upgrade`, then `terraform validate`. It reports
   almost everything below, with the line to change. What it does not report:
   - the value of a variable: that error shows at plan
   - a wrong `!` in [`hotspot`](#the-exception-hotspot)
   - a comparison with a text, of a [list](#comparisons-with-a-list) or of a
     [bool](#comparisons-with-a-bool)
3. Run `terraform plan`. From 2.7.0 to 2.8, with the configuration changed as
   below, it shows no changes: the state is upgraded without touching the
   router. If it shows some, see
   [what to check](#what-to-check-in-the-first-plan) before you apply.
   `terraform init -upgrade` can install a later 2.x release: "BREAKING CHANGES"
   of 2.10.0 and later in the
   [changelog](https://github.com/forthal/terraform-provider-routeros/blob/main/CHANGELOG.md)
   describe what its first plan can show as well.

### Going back

1. Restore the old configuration and pin the version you came from, for
   example `version = "2.7.0"`.
2. Run `terraform init -upgrade`.
3. If you only planned with 2.8, the state is unchanged. After an apply, put
   the backup back, in every workspace you applied:

   ```shell
   terraform state push -force "before-2.8-$(terraform workspace show).tfstate"
   ```

   `-force` is needed because the backup is older than the state. It also turns
   off the check that the file belongs to this configuration and workspace, so
   make sure that it does: with the wrong file, Terraform manages the items of
   another workspace.

4. Run `terraform plan`. The backup does not know what was created or removed
   after it was made: import or remove those items by hand.

## Firewall lists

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

### Negated matchers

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

### The exception: hotspot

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

### Match mode of headers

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

To keep a text such as `"!80,443"` as the input, convert it. This gives `[]`
for an empty text and `null` for `null`:

```terraform
locals {
  ports_negated = var.ports == null ? false : startswith(trimspace(var.ports), "!")
  ports = var.ports == null ? null : [
    for v in split(",", trimprefix(trimspace(var.ports), "!")) :
    "${local.ports_negated ? "!" : ""}${trimspace(v)}" if trimspace(v) != ""
  ]
}
```

For `hotspot`, where each `!` stays with its value:

```terraform
locals {
  hotspot = var.hotspot == null ? null : [
    for v in split(",", var.hotspot) : trimspace(v) if trimspace(v) != ""
  ]
}
```

### Comparisons with a list

A list is never equal to a text. Terraform does not report such a comparison:
`== ""` is always false and `!= ""` always true, so a rule can be created that
was left out before.

```terraform
# before
locals {
  any_port = var.ports == ""
  only_80  = var.ports == "80"
}

resource "routeros_ip_firewall_filter" "ports" {
  count    = var.ports != "" ? 1 : 0
  chain    = "forward"
  action   = "accept"
  protocol = "tcp"
  dst_port = var.ports
}
```

```terraform
# after
locals {
  any_port = length(var.ports) == 0
  only_80  = var.ports == toset(["80"])
}

resource "routeros_ip_firewall_filter" "ports" {
  count    = length(var.ports) > 0 ? 1 : 0
  chain    = "forward"
  action   = "accept"
  protocol = "tcp"
  dst_port = var.ports
}
```

- `contains(var.ports, "80")` asks for something else: whether 80 is one of the
  ports.
- For `headers`, compare with a list: `var.headers == tolist(["dst:contains"])`.
- `length()` and `contains()` fail for `null`. If the variable can be `null`,
  write `try(length(var.ports), 0)` and `try(contains(var.ports, "80"), false)`.

The same goes for the attribute itself, such as
`routeros_ip_firewall_filter.web.dst_port == "80"`. Search the configuration
for `== "` and `!= "`.

### Data sources still return text

`routeros_ip_firewall` and `routeros_ipv6_firewall` return a matcher as
RouterOS writes it, `"!established,related"`. `split()` alone makes
`["!established", "related"]` of it, which is a mix and is refused. Use the
conversion above, with the attribute of the data source instead of
`var.ports`, and for `hotspot` the one for `hotspot`.

### From a list to a text

For `hotspot`, `join(",", ...)` gives the text RouterOS writes. For the others
it gives `"!80,!443"` where RouterOS writes `"!80,443"`. To get that, for a
script for example (not for `hotspot`, where it makes another rule):

```terraform
locals {
  web_ports   = try([for v in routeros_ip_firewall_filter.web.dst_port : v], []) # [] for null
  web_negated = anytrue([for v in local.web_ports : startswith(v, "!")])
  web_text    = "${local.web_negated ? "!" : ""}${join(",", [for v in local.web_ports : trimprefix(v, "!")])}"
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

## Bools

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

### Comparisons with a bool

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

## Required attributes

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

The older names `routeros_gre`, `routeros_ipip` and `routeros_vlan` change the
same way. `type` of the UPnP and NAT-PMP interfaces takes only `internal` and
`external` now, the two values RouterOS has.

Write the value the item has. `terraform state show` prints most of them. It
hides a passphrase; the router shows it:

```routeros
/interface wifi security multi-passphrase export show-sensitive
```

Some values look unusual but are right:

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
| the warning `headers has no match mode` | add [the mode the rule has](#match-mode-of-headers) |
| a required attribute that changes | the value differs from the one on the router: write the router's value |
| a rule that is created or destroyed | a `count` or `for_each` that [compares a list with a text](#comparisons-with-a-list) |
| an update of `mounts` or another list outside the firewall | the order, [coming from an older release](#older-releases) |
| an item to replace | stop: nothing in this release needs that |
