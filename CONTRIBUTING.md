# Contributing

Bug reports, ideas and pull requests are welcome. This page is the short
version: the rules are in [AGENTS.md](AGENTS.md), for people and coding agents
alike, and everything about the tests is in [TESTING.md](TESTING.md).

## Report a bug

Open an [issue](https://github.com/forthal/terraform-provider-routeros/issues/new/choose)
here, not in the upstream project. Say which version of the provider and of
RouterOS you use, and over which transport (`https`, `http`, `apis` or `api`).

Never paste passwords, keys, a state file or a whole export of a router: issues
are public. Report a vulnerability [in private](SECURITY.md).

Questions go to the
[discussions](https://github.com/forthal/terraform-provider-routeros/discussions).

## Change something

1. Fork the repository and make a branch from `main`, named like
   `fix/dhcp-lease-comment`. For a new resource or a large change, open an issue
   first.
2. Change the code and add a test: every bug fix has a test that fails without
   it, and every new attribute a test that sets it
   ([Changing the provider](AGENTS.md#changing-the-provider)).
   Use the shared [helpers](AGENTS.md#helpers).
3. If you changed a schema, `templates/` or `examples/`, run `make docs` and
   commit the result. `docs/` is generated, so do not edit it by hand.
4. Run the checks below.
5. Open a pull request to `main` and fill in its template.

You need the Go version of [go.mod](go.mod), and Terraform for the examples and
the tests on a router.

### Checks without a router

```sh
go test -timeout=30m ./routeros   # unit tests of the provider, about ten minutes with four CPUs
go test ./tools/...               # unit tests of the tools; some compare the provider with their tables
make lint                         # static analysis of what you changed; run "git fetch" first
make examples                     # validates every example
make schema-check                 # compares the provider with the RouterOS schemas
```

`make lint` compares with `origin/main`. In a clone of your own fork, add this
repository as a remote and compare with that:

```sh
git remote add routeros https://github.com/forthal/terraform-provider-routeros.git
git fetch routeros
make lint LINT_BASE=routeros/main
```

### Tests on a router

The acceptance tests run on RouterOS CHR in QEMU. Install QEMU first
(`brew install qemu`, or `apt install qemu-system-x86 qemu-utils`); `make` then
downloads RouterOS and starts the router. Never point the tests at a router you
use: they change its settings.

```sh
make testenv-up CHANNEL=stable
make testacc RUN='TestAccIpPoolTest'
make testenv-down
```

CI runs them on the current RouterOS release of every channel when a pull
request changes the provider, the examples or what these tests use
([CI](TESTING.md#ci)). It leaves out the longest tests
([`ROS_TEST_ALL_PAIRS`](TESTING.md#fields-that-hide-other-fields)) and those that
[need real hardware](TESTING.md#tests-that-cannot-run-on-chr). For an outside
contributor it starts after the maintainer approves the run.

### Try your build

Build the provider:

```sh
go build -o terraform-provider-routeros .
```

Let Terraform take it from your clone, in `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "forthal/routeros" = "/path/to/your/clone"
  }
  direct {}
}
```

Terraform then warns that it uses the override, and needs no `terraform init` for this provider. Remove the
block when you are done.

### A setting that RouterOS renamed

In `routeros/mikrotik_resource_drift.yaml`, under the RouterOS release that renamed it and the path of its menu, add
the name of the attribute (`tf`) and the new name in RouterOS (`mt`). Then write
`routeros/mikrotik_resource_drift.go` from it:

```sh
cd routeros && go run ../tools/drift/main.go
```

### Commit titles

Titles follow [Conventional Commits](https://www.conventionalcommits.org), and
the next version and the release notes come from them:

| Title | Release |
|---|---|
| `fix(ip_pool): ...` | patch |
| `feat(ip_pool): ...` | minor |
| `docs: ...`, `test: ...`, `ci: ...`, `chore: ...` | none |
| any type, with a `BREAKING CHANGE:` footer | major |

A change that users have to change their configuration for, or that makes an
unchanged configuration do something else, needs that footer, and it says
what to change
([Commits and branches](AGENTS.md#commits-and-branches)).

## AI assistants

AI coding assistants help to develop this fork: with code, tests, documentation and reviews. Every change passes the
same tests and the same review, whoever wrote it, and the maintainer decides what is merged.

## License

The project is under the [MPL-2.0](LICENSE.md), and so is what you contribute.
If you take code from another project, name its author and its license in the
pull request.
