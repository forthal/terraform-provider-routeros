# Terraform Provider RouterOS

![module testing workflow](https://github.com/forthal/terraform-provider-routeros/actions/workflows/module_testing.yml/badge.svg?branch=main)

This is a fork of [terraform-routeros/terraform-provider-routeros](https://github.com/terraform-routeros/terraform-provider-routeros), published as `forthal/routeros`. It is tested on the current RouterOS release of every MikroTik channel (long-term, stable, testing, development); see [TESTING.md](TESTING.md).

To move existing state from the upstream provider, change `source` to `forthal/routeros`, then run:

```sh
terraform state replace-provider terraform-routeros/routeros forthal/routeros
terraform init -upgrade
```

**Note**: In release 1.43, the resource schemas have been changed:
* `routeros_routing_bgp_connection`
* `routeros_ipv6_neighbor_discovery`
* `routeros_interface_wireguard_peer`

For the first two to work correctly, you must remove the resource state (`terraform state rm <name>`) and import it again (`terraform import [options] <name> <id>`).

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
      source = "forthal/routeros"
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

## Changelog

For a detailed changelog, please see the [changelog.md](CHANGELOG.md).

## Contributing
This version of the module greatly simplifies the process of adding new resources.
You are welcome!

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
    version = "1.85.1"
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
