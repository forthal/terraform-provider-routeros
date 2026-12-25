# Terraform Provider RouterOS

[![Acceptance tests on main](https://github.com/forthal/terraform-provider-routeros/actions/workflows/module_testing.yml/badge.svg?branch=main&event=workflow_dispatch)](https://github.com/forthal/terraform-provider-routeros/actions/workflows/module_testing.yml?query=branch%3Amain+event%3Aworkflow_dispatch)

This is a fork of [terraform-routeros/terraform-provider-routeros](https://github.com/terraform-routeros/terraform-provider-routeros), published in the Terraform Registry as [`forthal/routeros`](https://registry.terraform.io/providers/forthal/routeros/latest). It keeps the resource and data source names of upstream, but many attributes have another type, so most configurations [need changes](#switching-from-terraform-routerosrouteros). What is different:

- **RouterOS support.** It tests the current release of each MikroTik channel: long-term, stable, testing and development (in December 2026: 7.24.8, 7.25.3 and 7.26rc2; `make testenv-versions` shows the current ones). Long-term and stable are supported; testing and development are tested as an early warning. Parameters that RouterOS renamed or removed are translated, and attributes that no supported release takes were renamed or removed. Older RouterOS releases are not tested.
- **Testing.** Every change is tested on RouterOS CHR in QEMU, on the newest release of every channel: `make check` starts the routers on your machine, and CI runs the same on every pull request that changes the provider, and on `main` when MikroTik publishes a new release (the badge above). See [TESTING.md](TESTING.md).
- **Upstream pull requests.** Open pull requests from upstream that fix or extend the provider are reviewed, tested and taken over. Their authors are credited as co-authors of the commits, or named in the pull request and the changelog when the fix was written independently.
- **Versions.** Releases start at 2.0.0 and include breaking changes; see [CHANGELOG.md](CHANGELOG.md).

### Development with AI assistants

AI coding assistants are used to develop this fork: to write code, tests and documentation and to review changes. Every change is checked the same way, whoever wrote it:

- the acceptance tests (`make check`) run on a fresh router of every RouterOS channel; the maintainer does not merge while long-term or stable fail;
- `make schema-check` compares every resource and attribute with the RouterOS schemas of each channel and of real devices;
- the whole pull request is reviewed for bugs before it is merged, and the maintainer merges.

### Other forks and providers

Compared on 2026-12-25, from the code, documentation, workflows and Registry pages of each project; the other projects were not run. The column names are the GitHub accounts of the projects.

| | This fork | the-maldridge | TohaUA | ripclap | ebogdum |
|---|---|---|---|---|---|
| Version compared | 2.17.0 | 1.100.0 | 2.11.0 | 2.0.4 | 5.0.1 |
| Origin | fork of upstream | fork of upstream | fork of upstream | fork of upstream | written from scratch |
| License | MPL-2.0 | MPL-2.0 | MPL-2.0 | MPL-2.0 | MIT |
| Registry | Terraform | Terraform | Terraform | OpenTofu | Terraform and OpenTofu |
| RouterOS, as the project states | current long-term and stable | long-term | 7.25 and later | 7.23 | 7.1 and later |
| Menus with a resource, of 441 with settings in RouterOS 7.25.3 | about 235 | about 225 | about 245 | about 365 | about 295 |
| Data sources | 17 | 16 | 32 | 308 | 286 |
| Transport | API and REST | API and REST | API and REST | API and REST | REST |
| Acceptance tests in CI | pull requests, on the current release of all four channels | pull requests, on 7.12 to 7.24 | pull requests, on 7.25.2 | started by hand, on 7.12 to 7.16; unit tests on pull requests | no CI in the repository; tests are run by hand |
| Moving from upstream | names stay; many attributes change type, and almost every firewall rule needs an edit | names stay | 25 old resource names are gone; secrets need an edit | names stay; a few attributes change | new configuration |
| Secrets kept out of the state | no | no | most of those you set (Terraform 1.11 and later) | no | the password of `routeros_user` (Terraform 1.11 and later) |
| Order of firewall rules | `routeros_move_items` | `routeros_move_items` | `routeros_move_items`, and an optional check of the order for the IPv4 filter | `routeros_move_items` | `routeros_rule_order` |
| Refuses changes that lock you out | no | no | IP services and MAC WinBox | firewall filter, IP services and MAC server | firewall, users, IP services, MAC server and more |
| Router certificate pinned by its fingerprint | yes | no | yes | no | no |
| Several routers in one provider block | no | no | no | no | yes |

ripclap covers the most menus, about 135 that this fork does not have. This fork has put its work into testing on every supported release and into attributes with the types RouterOS has. The number of menus is counted from the paths in the code; it does not say how many settings of a menu a resource has, or how well it is tested. Is something here wrong or out of date? Please open an issue.

### Switching from terraform-routeros/routeros

The full guide, with breaking changes and deprecations, is [Switching from terraform-routeros/routeros](docs/guides/migrate_from_upstream.md). In short:

1. Change `source` in `required_providers` and pin a version of the fork:

   ```terraform
   routeros = {
     source  = "forthal/routeros"  # was "terraform-routeros/routeros"
     version = "~> 2.0"
   }
   ```

   `~> 2.0` takes every 2.x release. Type changes do not wait for a 3.0: a 2.x minor release can ask for a change in your configuration (an attribute that becomes a list where RouterOS takes one, for example), and its release notes say what to change, under "BREAKING CHANGES" (see [Upgrading and troubleshooting](#upgrading-and-troubleshooting)). Prereleases from the `devel` branch (`2.x.y-devel.N`) install only when pinned exactly.

2. Back up the state, which upstream cannot read once the fork has written it. Then move it to the fork and install the fork:

   ```sh
   terraform state pull > "before-switch-$(terraform workspace show).tfstate"
   terraform state replace-provider registry.terraform.io/terraform-routeros/routeros registry.terraform.io/forthal/routeros
   terraform init -upgrade
   ```

3. Change the configuration. Almost every firewall rule needs it (`dst_port = "80,443"` is `dst_port = ["80", "443"]` now), and other lists, yes/no attributes and renamed attributes do too. `terraform validate` reports almost every line; the guide says where to find what to write.

4. Run `terraform plan`. With the configuration changed, most resources show no change. Read each change that is left before you apply, as it can change what the router does: a blackhole route without `blackhole = true` in the configuration becomes a normal route, for example, and a new order of `mounts` restarts the container once. Step 6 of the guide lists the ones to expect most.

Expect deprecation warnings for parameters that RouterOS replaced while a supported release still takes the old configuration, for example `add_path_out` of BGP connections and templates (use `output.add_path`, RouterOS 7.22) and the `routeros_bridge_mlag` resource (use the `mlag_*` attributes of `routeros_interface_bridge`, RouterOS 7.22). The guide lists them all.

## Purpose

This provider allows you to configure Mikrotik routers using [old API](https://help.mikrotik.com/docs/display/ROS/API) or [REST API](https://help.mikrotik.com/docs/display/ROS/REST+API), using or not using TLS.

From version 1.0.0, the provider has been rewritten by [vaerh](https://github.com/vaerh), and their [fork](https://github.com/vaerh/terraform-provider-routeros) has now been merged. This version drastically improves adding new endpoints to the provider, enabling significantly easier development. [vaerh](https://github.com/vaerh) has been added as a maintainer to this project.

_We are not affiliated in any way with Mikrotik or the development of RouterOS_
## Using the provider

To get started with the provider, you first need to enable the REST API on your router. [You can follow the Mikrotik documentation on this](https://help.mikrotik.com/docs/display/ROS/REST+API), but the gist is to create an SSL cert (in `/system/certificates`) and enable the `web-ssl` service (in `/ip/services`) which uses that certificate. After that, include the following in your Terraform manifests:

```terraform
terraform {
  required_providers {
    routeros = {
      source  = "forthal/routeros"
      version = "~> 2.0"
    }
  }
}

provider "routeros" {
  hosturl  = "(http|https|api|apis)://my.router.local[:port]"
  username = "my_username"
  password = "my_super_secret_password"
}

```

For more in-depth documentation about each of the resources and datasources, please read the [documentation on Hashicorp's Provider registry](https://registry.terraform.io/providers/forthal/routeros/latest/docs)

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
any Terraform since 0.12 and OpenTofu can load it; tests run on the newest
Terraform 1.x only. See [TESTING.md](TESTING.md).

## Upgrading and troubleshooting

The 2.x line has no major release to wait for: a minor release can remove an
attribute, rename one or change its type. Each such release lists what to
change under "BREAKING CHANGES" in its [release notes](https://github.com/forthal/terraform-provider-routeros/releases)
and in [CHANGELOG.md](CHANGELOG.md): read them before you raise the version
you pin, or after `terraform init -upgrade` picked up a new one.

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
as it is. An attribute is removed only after at least one earlier minor
release marked it deprecated, so you saw a warning for it first.

**An attribute was renamed.** Until the old name is removed, it still works,
and every plan warns:

```
Warning: Argument is deprecated
```

with the new name in the message. Use the new name:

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

## Changelog

For a detailed changelog, please see the [changelog.md](CHANGELOG.md).

## Contributing
You are welcome! [CONTRIBUTING.md](CONTRIBUTING.md) says how to report a bug and how to
get a change in. Report a vulnerability in private, as [SECURITY.md](SECURITY.md) describes.

### Testing

You can build the provider locally to test fixes by following these intructions:
- Build and copy the provider where Terraform reads it
```
go build *.go && \
mkdir -p ~/.terraform.d/plugins/terraform.local/local/routeros/1.0.0/$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m) && \
mv main ~/.terraform.d/plugins/terraform.local/local/routeros/1.0.0/$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m)/terraform-provider-routeros_v1.0.0
```
- Change provider from 
```hcl
required_providers {
  routeros = {
    source  = "forthal/routeros"
    version = "~> 2.0"
  }
}
```

to
```hcl
required_providers {
  routeros = {
    source  = "terraform.local/local/routeros"
    version = "1.0.0"
  }
}
```
- Clean your providers, init and apply
- Alternatively, you can edit/create ~/.terraformrc add add a provider installation block like:
```hcl
provider_installation {
  dev_overrides {
     "forthal/routeros" = "/path/to/your/git/clone"
  }

  direct {
  }
}
```

and then build the provider using
```
go build -o terraform-provider-routeros *.go
```
in order for Terraform to find it.

### Running the tests

The acceptance tests (`TestAcc*`) need a real router. `make` starts disposable
RouterOS CHR routers in QEMU (`brew install qemu`, or `apt install
qemu-system-x86 qemu-utils`), provisions them and points the tests at them.

```sh
make check                              # everything, on every RouterOS channel in parallel
make check CHANNEL=stable               # everything, on one channel
make testenv-up CHANNEL=stable          # one router for this checkout
make testacc RUN='TestAccIpPoolTest'    # some acceptance tests against it
make smoke                              # terraform apply/plan/destroy against it
make testenv-down
```

[TESTING.md](TESTING.md) describes the test layers, the support policy, the
test routers and how to debug a test.

### Fixing RouterOS property drift

Sometimes RouterOS might introduce a breaking change on a property. You can easilfy contribute to the provider by following these intructions:

- Edit `routeros/mikrotik_resource_drift.yaml`. Add the resource used as well as the old property name and the new one
- Perform the generator. It should edit file `routeros/mikrotik_resource_drift.go`.
```bash
cd routeros/
go run ../tools/drift/main.go
```
- Submit your changes!

[Here](https://github.com/terraform-routeros/terraform-provider-routeros/pull/758/files) is a example of pull request.

## License

[Mozilla Public License 2.0](LICENSE.md) (MPL-2.0). It is the license of upstream, whose code this fork is built on, so it stays.
