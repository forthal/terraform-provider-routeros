# Terraform Provider for MikroTik RouterOS

[![Acceptance tests on main](https://github.com/forthal/terraform-provider-routeros/actions/workflows/module_testing.yml/badge.svg?branch=main&event=workflow_dispatch)](https://github.com/forthal/terraform-provider-routeros/actions/workflows/module_testing.yml?query=branch%3Amain+event%3Aworkflow_dispatch)

Terraform provider for MikroTik RouterOS 7, over its [REST API](https://manual.mikrotik.com/docs/developer-guides/rest-api/) or its [API](https://manual.mikrotik.com/docs/developer-guides/api/). It is a maintained fork of [terraform-routeros/terraform-provider-routeros](https://github.com/terraform-routeros/terraform-provider-routeros), whose last release is from March 2026, and is in the Terraform Registry as [`forthal/routeros`](https://registry.terraform.io/providers/forthal/routeros/latest).

- **Tested on RouterOS itself.** Every change to the provider runs on the current long-term, stable, testing and development release, on virtual routers. What needs real hardware is tested apart from that, or not at all ([TESTING.md](TESTING.md)).
- **Types that match RouterOS.** What RouterOS takes as a list is a list, and yes/no is `true` or `false`. Settings that RouterOS renamed between the supported releases are translated.
- **Safe Mode.** With [`safe_mode = true`](https://registry.terraform.io/providers/forthal/routeros/latest/docs#safe-mode), over the API (`apis://`), the router undoes most changes that cut the provider off from it.
- **Coming from upstream?** Resource names stay, but most configurations need edits, almost always in the firewall rules: see [Switching from terraform-routeros/routeros](#switching-from-terraform-routerosrouteros).

_This project is not affiliated with MikroTik._

## Using the provider

The provider connects with the REST API (`https://` or `http://`) or the API (`apis://` or `api://`). For the REST API over TLS, create a certificate on the router (`/certificate`), and turn on the service `www-ssl` with it (`/ip/service`); [MikroTik describes how](https://manual.mikrotik.com/docs/developer-guides/rest-api/). Then:

```terraform
terraform {
  required_providers {
    routeros = {
      source  = "forthal/routeros"
      version = "~> 3.0"
    }
  }
}

provider "routeros" {
  hosturl  = "https://router.example.com"
  username = "terraform"
  password = var.routeros_password

  # For a certificate that the router made itself; or ca_certificate = "ca.pem"
  tls_fingerprint = "9f86d081..."
}

variable "routeros_password" {
  type      = string
  sensitive = true
}
```

The provider checks the certificate of the router: see [The certificate of the router](https://registry.terraform.io/providers/forthal/routeros/latest/docs#the-certificate-of-the-router). Every resource, data source and option is in the [documentation](https://registry.terraform.io/providers/forthal/routeros/latest/docs).

### Supported versions

Only the newest release of each RouterOS 7 release channel is supported and
tested:

- **long-term** and **stable**: supported; every test must pass.
- **testing** and **development**: tested as an early warning; failures do not
  block a change. A fix for them may be merged before that version reaches
  stable, as long as long-term and stable still pass.

Older RouterOS releases are not tested and get no workarounds: the provider
follows the behaviour of the current long-term release and newer.
`make testenv-versions` shows the version behind each channel.

Terraform: the provider uses plugin protocol 5 (terraform-plugin-sdk/v2), so
any Terraform since 0.12 and OpenTofu can load it. The tests run on the newest
Terraform 1.x, and those that need no router also on the newest OpenTofu and on
version 1.10 of both. See [TESTING.md](TESTING.md). This fork is not in the
OpenTofu Registry, so with OpenTofu write the whole address:
`source = "registry.terraform.io/forthal/routeros"`.

## Switching from terraform-routeros/routeros

The full guide, with breaking changes and deprecations, is [Switching from terraform-routeros/routeros](docs/guides/migrate_from_upstream.md). In short:

1. Change `source` in `required_providers` and pin a version of the fork:

   ```terraform
   routeros = {
     source  = "forthal/routeros"  # was "terraform-routeros/routeros"
     version = "~> 3.0"
   }
   ```

   `~> 3.0` takes every 3.x release, and no 4.0: only a new major version asks for a change in your configuration. `~> 2.0` stays on the last 2.x release, which gets no more fixes. In the 2.x line minor releases asked for changes, too (an attribute that became a list where RouterOS takes one, for example). The release notes say what to change, under "BREAKING CHANGES" (see [Upgrading and troubleshooting](#upgrading-and-troubleshooting)). Prereleases from the `devel` branch (`3.x.y-devel.N`) install only when pinned exactly.

2. Back up the state, which upstream cannot read once the fork has written it. Then move it to the fork and install the fork:

   ```sh
   terraform state pull > "before-switch-$(terraform workspace show).tfstate"
   terraform state replace-provider registry.terraform.io/terraform-routeros/routeros registry.terraform.io/forthal/routeros
   terraform init -upgrade
   ```

   With OpenTofu, use `tofu`, and the address that is in the state: `registry.opentofu.org/terraform-routeros/routeros`.

3. Change the configuration. Almost every firewall rule needs it (`dst_port = "80,443"` is `dst_port = ["80", "443"]` now), and other lists, yes/no attributes and renamed attributes do too. `terraform validate` reports almost every line; the guide says where to find what to write.

4. Run `terraform plan`. With the configuration changed, most resources show no change. Read each change that is left before you apply, as it can change what the router does: a blackhole route without `blackhole = true` in the configuration becomes a normal route, for example, and a new order of `mounts` restarts the container once. Step 6 of the guide lists the ones to expect most.

Expect deprecation warnings for parameters that RouterOS replaced while a supported release still takes the old configuration, for example `add_path_out` of BGP connections and templates (use `output.add_path`, RouterOS 7.22) and the `routeros_bridge_mlag` resource (use the `mlag_*` attributes of `routeros_interface_bridge`, RouterOS 7.22). The guide lists them all.

## Upgrading and troubleshooting

A release that removes an attribute, changes its type or changes what an
unchanged configuration does is a new major version, from 3.0 on. A new name for
an attribute is none: the old one goes on working, with a warning, until a major
version removes it. In the 2.x line such changes came in minor releases. Every
release with such changes, 2.x or major, lists what to change under "BREAKING
CHANGES" in its
[release notes](https://github.com/forthal/terraform-provider-routeros/releases)
and in [CHANGELOG.md](CHANGELOG.md): read them before you raise the version
you pin. With `~> 2.0` Terraform stays on the last 2.x release, which gets no
more fixes: pin `~> 3.0`.

**An attribute was removed, and your configuration still sets it.** `terraform
plan` fails:

```
Error: Unsupported argument

  on main.tf line 12, in resource "routeros_ip_dhcp_server" "lan":
  12:   old_attribute = "x"

An argument named "old_attribute" is not expected here.
```

Delete the line. The state needs nothing: when the provider reads it, it
drops attributes its schema no longer has, and the value on the router stays
as it is. An attribute is removed only after at least one earlier
release marked it deprecated, so you saw a warning for it first.

**An attribute was renamed.** Until the old name is removed, it still works,
and every plan warns:

```
Warning: Argument is deprecated
```

with the new name in the message. (Only the three names that began with a digit,
such as `3gpp_info`, which a `.tf.json` file could have, stopped working at once
in 3.0.0.) Use the new name:

```terraform
# before
old_name = "x"
# after
new_name = "x"
```

Both names are the same field on the router, and the provider reads it on
refresh, so the plan after the change is empty. Once the old name is
removed, it fails as above.

**An attribute changed its type** (for example a string that becomes a list,
where RouterOS takes several values). The provider upgrades the state
itself, but the configuration needs the new type, or `terraform plan` fails:

```
Error: Incorrect attribute value type

Inappropriate value for attribute "servers": list of string required.
```

Change the value as the release notes say:

```terraform
# before
servers = "192.0.2.1,192.0.2.2"
# after
servers = ["192.0.2.1", "192.0.2.2"]
```

## Other forks and providers

Compared on 2026-12-25 from the code, documentation, workflows and Registry pages of each project; this fork and upstream on 2026-12-31. The other projects were not run. The column names are the GitHub accounts of the projects.

| | This fork | upstream | the-maldridge | TohaUA | ripclap | ebogdum |
|---|---|---|---|---|---|---|
| Version compared | 2.24.0 | 1.99.1 | 1.100.0 | 2.11.0 | 2.0.4 | 5.0.1 |
| Origin | fork of upstream | | fork of upstream | fork of upstream | fork of upstream | written from scratch |
| License | MPL-2.0 | MPL-2.0 | MPL-2.0 | MPL-2.0 | MPL-2.0 | MIT |
| Registry | Terraform | Terraform and OpenTofu | Terraform | Terraform | OpenTofu | Terraform and OpenTofu |
| RouterOS, as the project states | current long-term and stable | 7.12, 7.15 and 7.16 tested | long-term | 7.25 and later | 7.23 | 7.1 and later |
| Menus with a resource, of about 440 with settings in RouterOS 7.25.3 | about 315 | about 220 | about 225 | about 245 | about 365 | about 295 |
| Data sources | 27 | 16 | 16 | 32 | 308 | 286 |
| Transport | API and REST | API and REST | API and REST | API and REST | API and REST | REST |
| Acceptance tests in CI | pull requests, on the current release of all four channels | pull requests, on 7.12 to 7.16 | pull requests, on 7.12 to 7.24 | pull requests, on 7.25.2 | started by hand, on 7.12 to 7.16; unit tests on pull requests | no CI in the repository; tests are run by hand |
| Moving from upstream | names stay; many attributes change type, and almost every firewall rule needs an edit | | names stay | 25 old resource names are gone; secrets need an edit | names stay; a few attributes change | new configuration |
| Secrets kept out of the state | no | no | no | most of those you set (Terraform 1.11 and later) | no | the password of `routeros_user` (Terraform 1.11 and later) |
| Order of firewall rules | `routeros_move_items`, before or after a given rule, and a check of the order | `routeros_move_items` | `routeros_move_items` | `routeros_move_items`, and an optional check of the order for the IPv4 filter | `routeros_move_items` | `routeros_rule_order` |
| Against locking yourself out | `safe_mode`: most changes that cut off the provider are undone (API only) | no | no | refuses some changes of IP services and MAC WinBox | refuses some changes of the firewall filter, IP services and MAC server | refuses some changes of the firewall, users, IP services, MAC server and more; resources that run the Safe Mode commands |
| Router certificate pinned by its fingerprint | yes | no | no | yes | no | no |
| Several routers in one provider block | no | no | no | no | no | yes |

ripclap and ebogdum cover more menus and have far more data sources. This fork puts its work into testing on every supported release and into attributes with the types RouterOS has. The number of menus is counted from the paths in the code; it does not say how many settings of a menu a resource has, or how well it is tested. Is something here wrong or out of date? Please open an issue.

## Contributing

You are welcome! [CONTRIBUTING.md](CONTRIBUTING.md) says how to report a bug, how to get a change in and how to try a build of your own. Report a vulnerability in private, as [SECURITY.md](SECURITY.md) describes. What changed in each release is in [CHANGELOG.md](CHANGELOG.md).

This fork takes over open pull requests of upstream that fix or extend the provider, after a review and tests, and names their authors. The provider owes its present form to [vaerh](https://github.com/vaerh), who rewrote it for version 1.0.0, and to everybody who worked on it upstream.

## License

[Mozilla Public License 2.0](LICENSE.md) (MPL-2.0). It is the license of upstream, whose code this fork is built on, so it stays.
