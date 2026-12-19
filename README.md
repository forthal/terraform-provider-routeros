# Terraform Provider RouterOS

![module testing workflow](https://github.com/GNewbury1/terraform-provider-routeros/actions/workflows/release.yml/badge.svg?branch=main)

**Note**: In release 1.43, the resource schemas have been changed:
* `routeros_routing_bgp_connection`
* `routeros_ipv6_neighbor_discovery`
* `routeros_interface_wireguard_peer`

For the first two to work correctly, you must remove the resource state (`terraform state rm <name>`) and import it again (`terraform import [options] <name> <id>`).

## Purpose

This provider allows you to configure Mikrotik routers using [old API](https://help.mikrotik.com/docs/display/ROS/API) or [REST API](https://help.mikrotik.com/docs/display/ROS/REST+API), using or not using TLS.
Compatibility testing is only performed within ROS version 7.x.

From version 1.0.0, the provider has been rewritten by [vaerh](https://github.com/vaerh), and their [fork](https://github.com/vaerh/terraform-provider-routeros) has now been merged. This version drastically improves adding new endpoints to the provider, enabling significantly easier development. [vaerh](https://github.com/vaerh) has been added as a maintainer to this project.

_We are not affiliated in any way with Mikrotik or the development of RouterOS_
## Using the provider

To get started with the provider, you first need to enable the REST API on your router. [You can follow the Mikrotik documentation on this](https://help.mikrotik.com/docs/display/ROS/REST+API), but the gist is to create an SSL cert (in `/system/certificates`) and enable the `web-ssl` service (in `/ip/services`) which uses that certificate. After that, include the following in your Terraform manifests:

```terraform
terraform {
  required_providers {
    routeros = {
      source = "terraform-routeros/routeros"
    }
  }
}

provider "routeros" {
  hosturl  = "(http|https|api|apis)://my.router.local[:port]"
  username = "my_username"
  password = "my_super_secret_password"
}

```

For more in-depth documentation about each of the resources and datasources, please read the [documentation on Hashicorp's Provider registry](https://registry.terraform.io/providers/terraform-routeros/routeros/latest/docs)

### Versions tested

- go 1.24.2 and ROS 7.12, 7.15, 7.16 (stable)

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
    source  = "terraform-routeros/routeros"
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
     "terraform-routeros/routeros" = "/path/to/your/git/clone"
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

### Running acceptance tests locally

The acceptance tests (`TestAcc*`) need a real router. `make` starts a
disposable RouterOS CHR in QEMU, provisions it and points the tests at it
(design: [ADR-0001](adr/0001-test-environment.md)).

Prerequisites: [QEMU](https://www.qemu.org/) (`brew install qemu`, or
`apt install qemu-system-x86 qemu-utils`; for `ARCH=arm64` on Linux also
`qemu-system-arm qemu-efi-aarch64`), Go and Terraform. The make targets run
`go run ./tools/testenv`, which can also be called directly.

```sh
make testenv-versions                   # version behind each channel: long-term, stable, testing, development
make testenv-up CHANNEL=stable          # or VERSION=7.25.3; optionally ARCH=arm64, NAME=other
make testacc RUN='TestAccIpPoolTest'    # TF_ACC=1 go test ./routeros against that router
make testenv-list                       # routers and their ports
make testenv-down                       # stop the router and delete its disk
```

To check everything at once, provider and code:

```sh
make check                              # build, vet, unit tests, then the whole acceptance suite
make check CHANNEL=long-term SHARDS=6   # on another RouterOS version, more routers in parallel
```

`make check` runs the acceptance suite on `SHARDS` (default 4) fresh routers
in parallel and removes them afterwards; it takes about 5 minutes with
emulation. `go test ./routeros` without `TF_ACC` runs only the unit tests.

- Images are downloaded from download.mikrotik.com, checked against the
  published sha256 and cached in `~/.cache/routeros-chr/`. So are extra
  packages: `container` is installed by default (`routeros_interface_veth`
  needs it); `PACKAGES=none` skips it, `PACKAGES=a,b` picks others. Each router runs
  on a throw-away overlay, so every `testenv-up` starts from factory state.
- `NAME` defaults to the name of the current directory (git worktree), so
  several checkouts can each run their own router at the same time. Every
  router gets its own block of ports, on 127.0.0.1 only.
  A small proxy process (`testenv proxy`, started by `up`, stopped by `down`)
  serves these ports in front of QEMU's port forwarding, which resets
  connections opened at the same moment.
- `eval "$(make -s testenv-env)"` exports `ROS_HOSTURL`, `ROS_USERNAME`,
  `ROS_PASSWORD`, `ROS_VERSION` and the `ROS_TEST_*_PORT` variables, for running
  `go test` yourself.
- KVM is used when `/dev/kvm` is available; elsewhere (e.g. macOS) QEMU
  emulates the CPU, which is slower but works: a router boots in about 25 s
  (about 60 s with the `container` package, which needs a reboot).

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
