---
page_title: "Switching from terraform-routeros/routeros"
subcategory: ""
---

# Switching from terraform-routeros/routeros

This provider is a fork of
[terraform-routeros/terraform-provider-routeros](https://github.com/terraform-routeros/terraform-provider-routeros),
published in the Terraform Registry as `forthal/routeros`. The resource and
data source names are the same, so a configuration written for
`terraform-routeros/routeros` keeps working. Terraform tracks which provider
owns each resource in the state, so moving to the fork takes three steps.

## 1. Change the provider source

In `required_providers`, change the source and pin a version of the fork:

```terraform
terraform {
  required_providers {
    routeros = {
      # was: source = "terraform-routeros/routeros"
      source  = "forthal/routeros"
      version = "2.0.0-devel.1"
    }
  }
}
```

The `provider "routeros"` block and the resources stay as they are. If a
module of yours has its own `required_providers`, change it there too.

### Which version to pin

The fork starts at 2.0.0, so that it never collides with the 1.x versions
of the upstream provider. Check the published versions on the
[Registry page](https://registry.terraform.io/providers/forthal/routeros/latest)
or with:

```shell
curl -s https://registry.terraform.io/v1/providers/forthal/routeros/versions
```

- While only prereleases are published (such as `2.0.0-devel.1`), pin the
  exact version: `version = "2.0.0-devel.1"`. Terraform never picks a
  prerelease on its own: without `version`, or with `~> 2.0` or `>= 2.0.0-devel.1`,
  `terraform init` fails with `no available releases match the given
  constraints`.
- Once 2.0.0 is released, use `version = "~> 2.0"`. It takes new 2.x
  releases, which add features and fixes, and stops before 3.0.0, the next
  release with breaking changes.

## 2. Move the state to the fork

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

Run it once in every configuration and workspace whose state holds
`terraform-routeros/routeros` resources. `terraform providers` shows which
provider the state uses.

## 3. Install the fork

```shell
terraform init -upgrade
```

This installs `forthal/routeros` and rewrites `.terraform.lock.hcl` without
the entry for `terraform-routeros/routeros`. Commit the lock file.

If you ran `terraform init` before step 2, Terraform installs both providers
and keeps both in the lock file: run step 2 and then `terraform init -upgrade`
again.

## 4. Check the plan

```shell
terraform plan
```

For a configuration that does not use anything listed below, the plan has no
changes. The steps above were checked this way on RouterOS 7.25.3: a bridge,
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
| `routeros_container_mounts` | imported by `.id` instead of name |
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
from the configuration. The warnings for `add_path_out` and
`routeros_bridge_mlag` come with the releases after 2.0.0-devel.1; that
release already translates `add_path_out` for RouterOS 7.22 without a
warning.

## Going back

To return to the upstream provider, run the same steps the other way:
change `source` back to `terraform-routeros/routeros`, run
`terraform state replace-provider registry.terraform.io/forthal/routeros
registry.terraform.io/terraform-routeros/routeros` and `terraform init
-upgrade`. Attributes that exist only in the fork must be removed from the
configuration first.
