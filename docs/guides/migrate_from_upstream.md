---
page_title: "Switching from terraform-routeros/routeros"
subcategory: ""
---

# Switching from terraform-routeros/routeros

This provider is a fork of
[terraform-routeros/terraform-provider-routeros](https://github.com/terraform-routeros/terraform-provider-routeros),
published in the Terraform Registry as `forthal/routeros`. The resource and
data source names are the same, but many attributes have another type: what
RouterOS takes as a list is a list, for example `dst_port = ["80", "443"]`.
Almost every configuration with firewall rules needs a change, see step 5.

Terraform tracks which provider owns each resource in the state, so the state
moves to the fork too.

## 1. Back up the state

```shell
terraform state pull > "before-switch-$(terraform workspace show).tfstate"
```

Do this in every configuration and workspace; the name has the workspace in
it, so that one backup does not overwrite another. The first apply with the fork
upgrades the state, and the upstream provider cannot read it afterwards. The
file holds passwords and keys, so keep it out of the repository.

## 2. Change the provider source

In `required_providers`, change the source and pin a version of the fork:

```terraform
terraform {
  required_providers {
    routeros = {
      # was: source = "terraform-routeros/routeros"
      source  = "forthal/routeros"
      version = "~> 3.0"
    }
  }
}
```

With OpenTofu, write `source = "registry.terraform.io/forthal/routeros"`: the fork
is not in the OpenTofu Registry, where OpenTofu looks for the short form.

The `provider "routeros"` block stays as it is. If a
module of yours has its own `required_providers`, change it there too.

### Which version to pin

The fork starts at 2.0.0, so that it never collides with the 1.x versions
of the upstream provider. Use `version = "~> 3.0"`: it takes every 3.x
release, and no 4.0. Only a new major version asks for a change in your
configuration. In the 2.x line minor releases did too (an attribute that became
a list where RouterOS takes one, for example). `~> 2.0` stays on the last 2.x
release, which gets no more fixes.

The release notes say what to change, under "BREAKING CHANGES". Read them before
you upgrade. From 3.0 on, a line that you remove from a resource sets many more
attributes back on the router: see [Removing a line](removing_a_line.md). **A removed
`disabled = true` turns the item on**, such as a firewall rule or a user, also if you removed
the line while you used release 2.24: read the first plan after that update before you apply
it. A few items go off without the line `disabled = false`, such as a PPPoE client, or a
HotSpot, whose network is then open without a login. For 2.8
there is a guide, too, [Upgrading to 2.8](https://registry.terraform.io/providers/forthal/routeros/latest/docs/guides/upgrade_2_8).
The published versions are on the
[Registry page](https://registry.terraform.io/providers/forthal/routeros/latest).

Prereleases built from the `devel` branch (`3.x.y-devel.N`) are published
too, for testing a fix before it is released. Terraform installs a
prerelease only when the version is pinned exactly, for example
`version = "3.1.0-devel.1"`; `~> 3.0` and `>=` constraints never select one.

## 3. Move the state to the fork

```shell
terraform state replace-provider \
  registry.terraform.io/terraform-routeros/routeros \
  registry.terraform.io/forthal/routeros
```

Terraform lists the resources it will change and asks for confirmation
(`-auto-approve` skips the question). It keeps a backup of the state next to
it. With a remote backend, run it where `terraform init` has already been
run for that backend. The short form `terraform-routeros/routeros
forthal/routeros` does the same.

With OpenTofu, the address in the state is another one, and the short form does not
work, as OpenTofu reads it as an address in its own registry:

```shell
tofu state replace-provider \
  registry.opentofu.org/terraform-routeros/routeros \
  registry.terraform.io/forthal/routeros
```

Run it once in every configuration and workspace whose state holds
`terraform-routeros/routeros` resources. `terraform providers` shows which
provider the state uses.

## 4. Install the fork

```shell
terraform init -upgrade
```

This installs `forthal/routeros` and rewrites `.terraform.lock.hcl` without
the entry for `terraform-routeros/routeros`. Commit the lock file.

If you ran `terraform init` before step 3, Terraform installs both providers
and keeps both in the lock file: run step 3 and then `terraform init -upgrade`
again.

## 5. Change the configuration

`terraform validate` reports almost every line to change. What to write is in
these places; the upstream provider has none of these changes, so all of them
apply:

1. "Breaking changes in 2.0", further down on this page: attributes that were
   renamed or removed.
2. "BREAKING CHANGES" of 2.5.0, 2.6.0 and 2.7.0 in the
   [changelog](https://github.com/forthal/terraform-provider-routeros/blob/main/CHANGELOG.md):
   lists outside the firewall, and the values of data source filters and
   import IDs. A comma in `filter` does not mean "or" any more: write several
   values in a `match` block of the data source.
3. [Upgrading to 2.8](https://registry.terraform.io/providers/forthal/routeros/latest/docs/guides/upgrade_2_8):
   the lists of the firewall, bools and required attributes. It also says what
   `terraform validate` does not report.
4. "BREAKING CHANGES" of 2.10.0 and later in the same changelog: attributes that
   became text, values that the plan refuses now, and changes that only the plan
   shows (step 6). The plan also refuses the start of a RouterOS keyword, such as
   `no` for `none`, which the upstream provider sent as it was: write the full
   word, which the message names. Write `required` for `require` in
   `use_encryption`, `use_ipv6` and `use_mpls` of `routeros_ppp_profile`, where
   the upstream provider takes only `require`. RouterOS stores `required` for
   both, so nothing changes on the router.
5. Terraform hides more secrets than with the upstream provider
   ([Secrets](https://registry.terraform.io/providers/forthal/routeros/latest/docs#secrets)).
   `terraform validate` does not report this: the plan stops with "Output refers
   to sensitive values" until a root `output` that uses one has
   `sensitive = true`, and with "Invalid for_each argument" where `for_each`
   does.

## 6. Check the plan

```shell
terraform plan
```

With the configuration changed, most resources show no change. Read each change
that is left before you apply, as it can change what the router does. These are
the ones to expect most; "BREAKING CHANGES" of 2.10.0 and later in the
[changelog](https://github.com/forthal/terraform-provider-routeros/blob/main/CHANGELOG.md)
describe more, such as a comment or a matcher that is only on the router. The
last three here **change what the router does**:

- A list that the upstream provider wrote in an order of its own can be put in
  the order of your configuration. For `mounts` of `routeros_container` that
  **restarts the container** once; the guide for 2.8 has the details.
- A resource with an attribute whose value comes from one that is hidden now
  shows an update once, with "this attribute value will be marked as sensitive"
  and "The value is unchanged". It changes nothing on the router.
- `blackhole` of `routeros_ip_route` and `routeros_ipv6_route`: a route that is a
  blackhole on the router shows `true -> false` if the configuration has
  `blackhole = false`, and `true -> null` if it has no `blackhole`. With the
  upstream provider `false` made the route a blackhole, too. The apply makes it
  a normal route, and **its traffic goes to the gateway**. Set
  `blackhole = true` to keep it a blackhole.
- `arp_gratuitous` of `routeros_interface_bridge_filter`: with the upstream
  provider `false` did not reach the router, so the rule matched gratuitous ARP
  packets, too. The plan adds `"false"`, and the rule then matches only the
  other ARP packets. Remove the attribute to keep the rule as it is. If the plan
  shows `"false" -> "true"`, write `false` to keep it: the upstream provider
  read every value of the router as `true`.
- `vlan_id` of `routeros_interface_bridge_filter`: a rule that has it only on the
  router shows `"10" -> null`, and the apply removes the matcher, so the rule
  matches every VLAN. Add `vlan_id` to the configuration to keep it. The same
  holds for `arp_hardware_type`, `ingress_priority` and `vlan_priority`: the
  upstream provider set them to `0` when they were removed from the
  configuration, so the plan can show `"0" -> null`. The other way round, it
  never sent a `0` that was added to an existing rule: the plan shows
  `+ ingress_priority = "0"`, and the rule then matches only priority 0 (or
  VLAN 0). Remove the attribute to keep the rule as it is.

The first plan also shows most values that only the router has as a removal,
with a warning that names them: the apply clears them on the router. The
warning has first what protects the router or its clients, such as
`src_address` of a firewall rule, `mac_address` of a hotspot IP binding or the
routing filters of a BGP connection. An attribute with a default of the
provider shows as a change to that default, such as `security` of
`routeros_snmp_community` to `none`, and the warning names it, too. A `false`
or a `0` shows where RouterOS has another value without it, such as
`conflict_detection` of `routeros_ip_dhcp_server`. An attribute that always has
a value, such as `igmp_snooping` of a bridge, does not show, and the router
keeps it. Write the values to keep into the configuration before. The start
page has more about
[the first apply](../index.md#the-first-apply-after-an-import-or-an-update-of-the-provider),
and [Removing a line](removing_a_line.md) says what happens to a line that you
remove after that. An item that is off on the router, and has no line for `disabled`, stays
off. Write `disabled = true` into the configuration before anyway: if a later plan replaces
the item, the new one is on. In the
[few menus where a new item is off](removing_a_line.md#items-that-go-off), such as a PPPoE
client, write `disabled = false` for one that is on.

The first plan can also add a `false`, a `0` or an empty text that has been in
your configuration for a long time. Older releases, also of the upstream
provider, did not send one that was added to an existing resource, and showed no
change. The apply writes it now, once.

Leave out `-refresh=false` until the first apply: with it, the plan also shows
an update without a change for every resource that has an attribute hidden now,
and it does not show the blackhole routes above.

The move of the state was checked on RouterOS 7.25.3: a bridge,
an IP address, an IP pool, a firewall address list and the
`routeros_interfaces` data source, applied with `terraform-routeros/routeros`
1.99.1 and then planned with `forthal/routeros` 2.0.0-devel.1, gave
`No changes`.

## Breaking changes in 2.0

The fork supports only the current release of each RouterOS channel
(long-term, stable, testing, development). Older RouterOS releases are not
tested and get no workarounds.

Attributes that no supported RouterOS release takes were renamed or removed,
and Terraform now rejects them at plan instead of the router at apply. The
[changelog](https://github.com/forthal/terraform-provider-routeros/blob/main/CHANGELOG.md)
lists them all; the most common are:

| Resource | Change |
|---|---|
| `routeros_interface_ethernet` | `full_duplex` removed; the duplex is part of `speed` (for example `1G-baseT-full`) |
| `routeros_interface_vlan` | `hw_offloaded` is read-only |
| `routeros_interface_pppoe_server` | the server settings (`authentication`, `default_profile`, `max_mtu`, `service_name` and others) moved to `routeros_pppoe_server` |
| `routeros_container_mounts` | the ID in the state is the `.id`, no longer the name. An import takes both: `*1`, or `name=…` if only one mount has that name |
| `routeros_container` | `auto_restart_interval` → `restart_interval` |
| `routeros_ipv6_firewall_mangle`, `routeros_ipv6_firewall_nat` | `ttl` → `hop_limit`, `new_ttl` → `new_hop_limit` |
| `routeros_routing_bgp_template` | `input.accept_comunities` → `input.accept_communities`; `as_override` and `remove_private_as` move into `output` |
| `routeros_tool_netwatch` | `http_code_min`, `http_code_max` → `http_codes` |
| `routeros_ip_address`, `routeros_ipv6_address` | `vrf` is read-only |

## Deprecation warnings

Some parameters were renamed or removed by RouterOS while a supported
release still takes the old configuration. The provider keeps those
attributes working and Terraform shows a warning at plan, for example:

```
Warning: Argument is deprecated

  with routeros_routing_bgp_connection.peer,
  on main.tf line 10, in resource "routeros_routing_bgp_connection" "peer":
  10:   add_path_out = "all"

RouterOS 7.22 replaced add-path-out with output.add-path: use
`output.add_path` instead.
```

| Resource | Attribute | Use instead |
|---|---|---|
| `routeros_routing_bgp_connection`, `routeros_routing_bgp_template` | `add_path_out` | `output.add_path` (RouterOS 7.22) |
| `routeros_bridge_mlag` (whole resource) | | the `mlag_heartbeat`, `mlag_peer_port` and `mlag_priority` attributes of `routeros_interface_bridge` (RouterOS 7.22) |
| `routeros_ip_ssh_server` | `always_allow_password_login` | `password_authentication` (RouterOS 7.21) |
| `routeros_routing_bgp_connection`, `routeros_routing_bgp_template` | `cluster_id`, `router_id`, `input.ignore_as_path_len` | nothing: RouterOS 7.20 removed them, the provider ignores them |
| `routeros_routing_bgp_connection`, `routeros_routing_bgp_template` | `input.accept_unknown` | nothing: removed in RouterOS 7.19 |
| `routeros_system_logging_action` | `bsd_syslog` | nothing: removed in RouterOS 7.18 |
| `routeros_ip_ssh_server` | `allow_none_crypto` | nothing: removed in RouterOS 7.17 |

`routeros_bridge_mlag` cannot be applied on RouterOS 7.22 and newer, which
is every supported release: move its settings to the bridge and remove it
from the configuration.

## Going back

The upstream provider cannot read a state the fork has written. To return to
it, restore the backup of step 1:

1. Restore the old configuration, with `source` and `version` of
   `terraform-routeros/routeros`.
2. Put the backup back. It names the upstream provider, so
   `replace-provider` is not needed:

   ```shell
   terraform state push -force "before-switch-$(terraform workspace show).tfstate"
   ```

   Do this in every workspace. `-force` is needed because the backup is older
   than the state. It also turns off the check that the file belongs to this
   configuration and workspace, so make sure that it does.

3. Run `terraform init -upgrade`, then `terraform plan`. The backup does not
   know what was created or removed after it was made: import or remove those
   items by hand.
