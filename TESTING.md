# Testing

How the provider is tested, what each layer catches, and how to run and debug
it. The design of the test routers is in
[ADR-0001](adr/0001-test-environment.md).

## Supported versions

**RouterOS.** Only the newest release of each RouterOS 7
[release channel](https://upgrade.mikrotik.com/routeros/NEWESTa7.stable)
is supported and tested:

| Channel | Tests must pass | Meaning |
|---|---|---|
| long-term | yes | supported |
| stable | yes | supported |
| testing | no | early warning |
| development | no | early warning |

A failure on long-term or stable blocks a merge (a rule of the maintainer;
GitHub does not enforce it). A failure on testing or
development is reported only. A fix for one of those is welcome, and may be
merged before that version reaches stable, as long as long-term and stable
still pass.

Older releases get no workarounds. When RouterOS changes a parameter, the
provider follows the behaviour of the current long-term release and newer.
Renames that RouterOS made before the current long-term release stay in
`routeros/mikrotik_resource_drift.yaml`. The conversions for parameters that
RouterOS removed or replaced are in `routeros/mikrotik_compatibility.go`. They
let configurations written for older releases keep working, and they apply on
every version.

`make testenv-versions` shows the version behind each channel today.

**Terraform.** The provider speaks plugin protocol 5
(terraform-plugin-sdk/v2), which every Terraform since 0.12 and OpenTofu
understands. The tests run on the newest Terraform 1.x, the `terraform` on
`PATH`. To test another binary, set `TF_ACC_TERRAFORM_PATH` for the acceptance
tests and `TERRAFORM` for `make smoke` and `make examples`. CI also runs the
tests without a router on the newest OpenTofu, and on Terraform and OpenTofu
1.10, the last ones without write-only attributes (`terraform_versions.yml`).
Versions before 1.10 should work, but nobody checks them.

The unit tests run the `terraform` on `PATH`. For OpenTofu, put a link with that
name to `tofu` there, and set `TF_ACC_PROVIDER_HOST=registry.opentofu.org`,
because OpenTofu looks for a short source address in its own registry. For a
version before 1.11, set `ROS_TEST_OLDER_TERRAFORM=1`: the tests of write-only
attributes are skipped, and `TestOlderTerraform` checks that `password_wo` is an
error and that a configuration without it works.

**Go.** The version in `go.mod`.

## Layers

| Command | Needs a router | What it checks |
|---|---|---|
| `go test -timeout=30m ./routeros` (without `TF_ACC`) | no | Unit tests: serialisation, drift table, compatibility conversions, schema helpers; `testLifecycle` on a fake router |
| `go test ./tools/...` | no | The tools themselves: the test environment, the schema check and the CI steps (`tools/ci`) |
| `make generate` | no | Writes the resources that have an own part (`tools/schema_changes/README.md`, "Generated resources"). `go test ./tools/...` fails when it would change a file, or an own part has a gap. |
| `make lint` | no | Static analysis with golangci-lint, only issues that are new since `origin/main`, the use of the shared helpers, and a build for a 32-bit system. See "Static analysis". |
| `make vulncheck` | no | Known vulnerabilities in the dependencies and in Go's standard library that the code reaches. See "Static analysis". |
| `make examples` | no | `terraform validate` of every example in `examples/` against the provider built from the checkout. These examples are the code shown in the documentation. |
| `make testacc` | yes | Acceptance tests (`TestAcc*`, about 185). Each runs twice, over the API (`apis://`) and over REST (`https://`): create, read, import, update, destroy. |
| `make smoke` | yes | Terraform as users run it: builds the provider, points Terraform at it (`dev_overrides`) and applies `tools/testenv/smoke/main.tf`, a small router setup, over REST and over the API. Apply must succeed, the next plan must be empty, destroy must succeed, and any Terraform warning or error fails it. |
| `make schema-check` | no | Compares every resource path and writable attribute of the provider with the RouterOS command tree (`/console/inspect`) of the newest release of each channel, as [tikoci/restraml](https://github.com/tikoci/restraml) publishes it for x86 and arm64 CHR, merged with the trees read from real devices (`tools/schema_changes/devices`: an RB5009 and a CRS310, for PoE, switch chip and RouterBOARD settings). Fails on an attribute none of them has, unless `tools/schema_changes/known.txt` lists it. It also compares the type of every writable attribute with what RouterOS takes, from the syntax dumps of CHR in `tools/schema_changes/syntax` and the list probe in `tools/schema_changes/lists` (yes/no, numbers and their range, time intervals, keywords, lists), and fails on a mismatch, or an attribute only the probe can decide that it has no verdict for, that `tools/schema_changes/known_types.txt` does not list. See `tools/schema_changes/README.md`. |
| `make check` | starts its own | All of the above except `make lint` and `make vulncheck`, on fresh routers of every channel |
| `make check-arm64` | starts its own | The tests of features only arm64 CHR has (names ending in `_arm64`: ZeroTier, Back to Home) and the smoke test, on one arm64 router |
| `make check-container` | starts its own | The container tests (`TestAccContainerTest_basic`, `TestAccContainerTest_forms`, `TestAccContainerConfigTest_directories`, `TestAccContainerConfigTest_writeOnly`, `TestAccUnsettableContainerFields`, `TestAccAppTest_basic`, `TestAccAppContainerCreatedAgain`, `TestAccAppContainerClearFields`, `TestAccAppContainerEnvironment`, `TestAccAppContainerEnvironmentReplaced`, `TestAccAppContainerNewText`, `TestAccAppContainerCatalog`, `TestAccAppContainerHidden` and `TestAccAppContainerEnvironmentBeforeOn`), on one router with `DEVICE_MODE=container` |

Every test that needs a router must be named `TestAcc*`: `make check` and CI
run only those on the test routers, and the unit test run skips them.

### Static analysis

`make lint` runs [golangci-lint](https://golangci-lint.run) with `errcheck`,
`govet`, `ineffassign`, `staticcheck`, `unused`, `nolintlint` and `gofmt`
(`.golangci.yml`).
The version is in the `Makefile`, and `go run` builds it, which takes a minute
or two the first time. `GOMAXPROCS=4 make lint` uses fewer CPUs.

- The code has older issues, so `make lint` reports only those
  on lines changed since the merge base with `origin/main` (`git fetch`
  first), uncommitted changes included. `LINT_BASE=origin/devel` compares with
  another branch, and `make lint-all` lists every issue.
- An issue that a change causes on a line it does not touch is not reported:
  a function whose last caller is deleted, or a use of something that an
  update in `go.mod` deprecates. `make lint-all` shows them.
- A file with the header `// Code generated ... DO NOT EDIT.` has no issues at
  all, also with `make lint-all`: golangci-lint skips it. Only a generator may
  write that header.
- An exception names the linter and the reason, which `nolintlint` checks:
  `//nolint:staticcheck // the only way to get this type`.
- A Go file that changes has to be formatted as a whole, because `gofmt`
  may realign the lines next to the changed ones.

`make lint` also builds everything for a 32-bit system (`GOARCH=386`), as a
release does. An `int` is shorter there, and a constant such as 4294967295 stops
the build: a function that takes such a limit takes `int64`.

`make lint` also runs `go run ./tools/helpers`: the resources and data sources
have to use the shared validators, comparisons and attributes of `routeros/`
(the table in AGENTS.md, "Helpers") instead of writing them again. Its message
names the helper.

- It reads the source of the schemas (`tools/helpers/rules.go`). A regular
  expression is recognised by the values it takes: one that takes `10s` and
  `1m30s` is one for a time, unless it also takes a value that the helper
  refuses or does not compare, such as `10s-1m`, `10s/10s` or `!10s`. A
  comparison counts only when all it does is compare the two parsed values.
- The helper gives the same plan as the code it replaces, with two exceptions
  that the message names. `PropDisabledRw` and `PropEnabled` keep the router's
  value when the attribute is left out (ADR-0003, decision 8). What the
  configuration had is another matter: removing `disabled = true` turns an item on
  where a new one is on (`routeros/provider_items_on.go`), and removing the
  `enabled = true` of a menu in `services` (`routeros/provider_services_off.go`)
  turns the service off. `BitsEqual` and
  `BytesEqual` keep it, too. In a released attribute that is a change of
  behaviour, which the pull request has to say.
- `tools/helpers/known.txt` has the places from before their rule. A line that
  no longer matches fails, and so does a new one: the list only gets shorter.
  `go run ./tools/helpers -update` removes the lines that no longer match. In
  a renamed file, change the name in its lines.
- Like the rest of `make lint`, it fails only for what changed since the merge
  base. When the list is already wrong there, as after two pull requests that
  each passed alone, it prints a warning.
  `go run ./tools/helpers -base origin/main -update` corrects the list, best in
  a pull request of its own.
- An exception in new code is a comment with a reason, at the end of the line
  or on a line of its own above it:
  `//helpers:allow number-regexp only multiples of 16`. One without a reason,
  or that matches nothing, fails.
- The schemas of older versions of a resource (`*_v0.go`) are not checked.

To add a rule:

1. Write it in `tools/helpers/rules.go`, with code that it has to report and
   similar code that is correct in `TestRules`, and its helpers in the table in
   AGENTS.md.
2. Run `go run ./tools/helpers -base origin/main -update`. It adds the places
   that `origin/main` already has to `known.txt`; only such lines may be new.
   Look at each: a rule that reports correct code is narrowed or removed, not
   worked around.
3. Run `make lint`. After a change of the rules nothing is only a warning: the
   list has to be right.

`make vulncheck` runs
[govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) and fails
on a known vulnerability that the code reaches. Go's standard library counts
too, in the version of Go that runs it: CI and the releases use exactly the
one in `go.mod`, so a newer Go on your machine can pass where CI fails. Repeat
CI with that version, for example `GOTOOLCHAIN=go1.27.5 make vulncheck`.

#### Before a commit

[pre-commit](https://pre-commit.com) can run the quick checks on every commit.
It is optional; CI checks the same. With pre-commit installed, turn it on in
your clone:

```sh
pre-commit install --allow-missing-config
```

It then formats the changed Go files with `gofmt` (add them again and repeat
the commit) and runs `make lint` on what the commit changes, which takes
some 15 seconds; a commit without Go files skips both. Tests and generated docs
stay in CI. The hook is shared by all worktrees of the clone;
`--allow-missing-config` lets it pass on branches without
`.pre-commit-config.yaml`. `git commit --no-verify` skips it once, and
`pre-commit uninstall` turns it off.

### Fields missing from the schema

When RouterOS reports a field that a resource schema lacks, the provider
warns "Field ... not found in the schema". Terraform's test framework ignores
warnings, so `make check` runs the acceptance tests with
`ROS_STRICT_SCHEMA=1`, which turns the warning into an error. A new RouterOS
release that adds a field therefore fails the tests until the schema has it.
Set `ROS_STRICT_SCHEMA=` (empty) to run without it.

### Bulk reads

`bulk_read_refresh` answers the reads of single items from one read of their
menu, after the first five of a menu. `TestAccBulkReadSameItems` compares both
reads for every menu of the provider the router has items in, and
`TestAccBulkReadRefresh` runs Terraform with the option. To run any other test
with it, and without the first five single reads:

```sh
ROS_BULK_READ_REFRESH=true ROS_TEST_BULK_READ=1 make testacc
```

### Safe Mode

`safe_mode` has unit tests with a fake router that has Safe Mode as RouterOS
does (`TestSafeMode*`), and acceptance tests with rules that really block the
API (`TestAccSafeMode*`). `TestAccSafeModeOfRouterOS` checks what the provider
relies on and ADR-0006 measured on one release: the limit of 100 changes, how
long a rule takes to work, and what RouterOS cannot undo.
`TestAccSafeModeHistoryNumbers` and `TestAccSafeModeUndoIsComplete` make up to
5000 small changes, until the numbers in `/system/history` get a digit more.
If that is further away, which depends on what ran on the router before, both
run without it and say so in the log. The tests with the fake router have that
point in any case.
`TestAccSafeModeUndoIsComplete` goes through a proxy that keeps a connection
which the provider has dropped, as the network of the CHR in CI does: a write
that is stuck there must not reach the router after the undo. The rules leave REST
alone, over which the tests look at the router and clean up. To run any other
test with the option, over the API only:

```sh
ROS_TEST_SAFE_MODE=1 make testacc RUN='TestAccIpPoolTest_basic/API'
```

Nobody else may use the router meanwhile: an undo takes back their changes, too.

### Fields that hide other fields

A read empties an attribute that RouterOS can unset and does not report. That
is wrong for a field that RouterOS keeps and hides because of another one, such
as `realm` of a routing rule with `action=drop`: every plan would put it back.
`TestAccUnsettableFieldsDepending` looks for such fields. It tries about 41500
pairs of values and takes ten minutes and more, so it runs only with
`ROS_TEST_ALL_PAIRS=1`:

```sh
ROS_TEST_ALL_PAIRS=1 make testacc RUN=TestAccUnsettableFieldsDepending
```

Run it after a change of `unsettableFields` or `MetaSetUnsetFields`. CI runs it
on `main` and when the workflow is started by hand, not in pull requests:

```sh
gh workflow run module_testing.yml --ref <branch>
```

It fails for a field that RouterOS refused in every pair; `neverAccepted` has
the exceptions. `TestAccHiddenFields` checks the fields it has found, in every
run. Such a field goes into `reportedWith`, or into `unreportedValues`, if its
removal shows in the other field. A field that RouterOS never shows is in
`unreportedValues`, too: of a generated resource by `not_shown` in its own part.

An update does not send an attribute that is not in the configuration, so
RouterOS has to keep a field that a write lacks, and to take the write.
`TestAccUpdateKeepsOtherFields` looks for fields it loses, such as
`client-listen-port` of a WireGuard peer, and for writes it refuses without
another field of the item, such as `connect-to` of an L2TP Ethernet interface.
It needs `ROS_TEST_ALL_PAIRS=1`, too, and takes about five minutes; CI runs it
in the same places. Its log lists the fields for which RouterOS refused every
value, or took only the one they have, and the types and modes it could not
set, so nothing is known about them. A field it finds goes into
`sentWithEveryUpdate`. What a value, type or mode needs goes into `keptSamples`
or `decidingNeeds`, or into a case of `TestAccUpdateWithoutCompanions`, which
runs every time.

### Tests of arm64-only features

x86 CHR has no ZeroTier package and no Back to Home. Their tests end in
`_arm64` and start with `testRequireArch(t, "arm64")`, which skips them
unless `ROS_ARCH` (set by the test environment) is `arm64`. `make check`
lists them as skipped; `make check-arm64` runs them on an arm64 router.
arm64 CHR always runs under TCG: its init is a 32-bit (AArch32) binary,
which Apple Silicon cannot run, so it does not boot under HVF (ADR-0001), and
GitHub's arm64 runners have no KVM. The arm64 menus of RouterBOARD buttons and USB
return an error on CHR: their tests run on a real router only (below).

### Tests that cannot run on CHR

A few tests need real hardware, so they skip on a virtual router:
`TestAccInterfaceWirelessTest_basic` and
`TestAccInterfaceWirelessBandAndWidth` (a wireless card, even with the
`wireless` package installed), and the ethernet switch, wifi interface, LED,
LTE and RouterBOARD tests.

Some of them look at the router itself (`needs` of `testLifecycle`): they run
where the menu has what they need, a radio or a LED, and say in the skip what
was missing. The others run where `ROS_HARDWARE` names the feature
(`tools/schema_changes/README.md`). The switch chip of the CRS1xx and CRS2xx
and 60 GHz radios have no test at all, because no test router has them:
`withoutLifecycle` lists them.

### Tests of a whole resource

Every resource has the same test, `testLifecycle`
(`routeros/provider_lifecycle_test.go`), over the API and REST:

1. created with only what is required (by the schema, or by RouterOS:
   `required`), and removed. In a menu with `set` only, the test first sets the
   arguments by hand on the router: they are not in the configuration, so they
   have to stay, with an empty plan
2. created with the first value of every argument
3. changed in place to the second values, or replaced where `replaced` says so
4. in the other spellings of a value, with an empty plan
5. changed on the router, behind the back of Terraform: the plan has to show it,
   and the apply puts it back. On the fake router that is every argument, on
   RouterOS one that needs no other: the comment, or else a yes or no. In the
   same step comes a second item of the menu, which has the first values
6. the own steps of the menu, without the second item, and then back to the second
   values, with it
7. imported by the ID, and by the name or the comment, and compared with the state:
   with the second item next to it, so that an import of the wrong one fails.
   What only RouterOS sets is not compared, as it can change on its own: the log
   says what differs
8. the optional attributes left out of the configuration (ADR-0003, decision 8):
   the router clears those whose removal is on the plan, and keeps the others.
   One that nothing clears is left out alone before that, and the plan has to
   fail with an error that names it. The test takes both from the schema and the
   rules (`mikrotik_clearing_rules.go`), so neither needs an entry
9. removed: the item is not on the router any more
10. with `place_before` in the schema: created before another item, and still
   there after a change, then imported next to it as in 7
11. with a secret that has a write-only twin (`routeros/provider_write_only_table.go`): created through the
   twin, then everything else changed with the same version, so that the secret is not sent again and has to
   stay, then another version. The state never has it (`routeros/provider_lifecycle_write_only_test.go`)

After each step the values on the router are compared, and Terraform plans
again, which has to be empty. Where the menu has a generated data source, that reads
the item after each step, too: by `match`, by `filter` and by each flag, and every value has
to be what the router reports (`routeros/provider_lifecycle_datasource_test.go`). The fake router also shows an argument that the
provider sent and no configuration of the test has, unless its schema has a default
for it, on its own or in a block. RouterOS has values of its own, so there nobody
can tell. A menu with `set` only (`settings: true`) has
nothing to remove: the test puts the values from before back, and compares them.
Where RouterOS makes the items of such a menu, `by` is the attribute that says which
one the test takes (`by: "interface"`). It has one value, and the import finds the
item by it, too.

A request has 30 seconds (`provider_lifecycle_hang_test.go`). One without an answer by
then fails the test, and the provider sends nothing more. The test asks for up to three
minutes whether RouterOS answers again. Then it removes an item only when that has
everything that the test sent for its own. The one that the request without an answer may
have added all the same has to be the only new item of the menu, too. In every other case
the test removes nothing, and names the items for a person to look at: somebody else can
have added one meanwhile, and after a restart the items can have other numbers. So it
names an item of its own that is gone, unless RouterOS has confirmed the removal. One case
is left: an item that somebody else adds in these seconds with exactly the same values
looks like the one of the test, and can be removed.

A test has two parts, in two files:

| File | What | Who writes it |
|---|---|---|
| `resource_<name>_lifecycle_test.go` | the standard part: the menu, and two different values for every argument | a person, or `make generate`, which writes it again when RouterOS gets new arguments |
| `resource_<name>_test.go` | the test function, with what is different in this menu (`lifecycleOwn`) | a person |

A generated resource (ADR-0007) has both in the first file: what is different is in
`test` of its own part. A step that needs Go is a function in a test file by hand,
which the own part names.

```go
// resource_ip_example_lifecycle_test.go
var lifecycleIpExample = lifecycle{
	resource: "routeros_ip_example",
	path:     "/ip/example",
	values: map[string]pair{
		"comment": {"lifecycle", "lifecycle changed"},
		"name":    {"lifecycle", "lifecycle-changed"},
		"timeout": {"1m30s", "2m"}, // as RouterOS writes it
	},
}

// resource_ip_example_test.go
func TestAccIpExampleTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleIpExample, lifecycleOwn{
		untested: why{"needs a certificate on the router": {"certificate"}},
	})
}
```

`lifecycleOwn` adds to the standard test and never replaces it. Every entry has
a reason, and the test fails without one:

| Entry | For |
|---|---|
| `values`, `config` | values the standard part cannot know: another resource (`ref`), or something of this router (`lookup`) |
| `from` | other values for a release and the newer ones, such as a word that an older one lacks. Against the fake router the test then runs once for each of them |
| `spelled` | another way to write the second value (`90s` for `1m30s`): the plan has to be empty |
| `defaults` | what RouterOS shows after an unset, where it is a default and not nothing |
| `untested`, `fixed` | an argument without values, or with the same one in every step |
| `required` | an argument that RouterOS wants in an add, and the schema has as optional |
| `replaced` | a change that replaces the item |
| `notReported`, `notImported` | a value RouterOS does not show, or that an import lacks |
| `skip` | a whole step (`minimal`, `update`, `drift`, `several`, `import`, `import by name`, `left out`); `update` only together with `left out`, which needs its values |
| `before`, `beforeImport`, `after` | own steps and checks: before the first step, between the change and the import, after the removal |

`skip` of `several` is for a menu where two items cannot be next to each other,
because an argument is `fixed` and RouterOS takes it only once. The test leaves
out by itself, and logs why: `several` where every argument has one value, or the
name is `fixed`; `import by name` where the values have no name and no comment;
and in `left out` an argument that the schema wants unless another one is there.

`lifecycleCertificates` and `lifecycleCertificate` are for an argument that
takes a certificate.

The same entry in several menus belongs into the standard. `needs` says what a
router needs for the test (a release, a package, an item in the menu); one
without it skips the test, and an answer other than from RouterOS fails it.

A new argument whose removal shows on the plan needs to say what clears it:
`TestEveryRemovalHasARule` fails for one that is neither in
`routeros/mikrotik_clearing_rules.go` nor in the list `unmeasured`.
`TestAccClearFields` measures the rules on a router: add the field there first.
For hardware that no test router has, `assumedWays` takes a rule from another
source, which its comment lists.

The state does not show that the router still has a removed value, and nor does
the plan after a step. So the provider of the tests reads the item again after
each update (`clearedServer`), and the apply fails when a removed value is still
there. Give an attribute that a test removes a value that is not the default.

Without `TF_ACC`, `go test ./routeros` runs the same steps against a fake router
that takes everything and reports it as it was sent. That checks the data and
what the provider sends, not what RouterOS does with it. `go test -short` leaves
it out, at about three seconds for a resource. Each of these tests runs in a
process of its own (`testFakeProcess`), as many at a time as there are CPUs
(`go test -parallel`): the provider, the RouterOS version and the environment
belong to a whole process. All of them take about ten minutes with four CPUs,
which is where `go test` stops by default, so give it more time:
`go test -timeout=30m ./routeros`.

Terraform reads the schema of the whole provider for each of its commands, and
a test has dozens of them. So a unit test that runs Terraform calls
`testUnitTest`, not `resource.UnitTest`: its provider has only the resources
that the steps name. `testLifecycle` does the same on a router, too, with
`testWithUsed`. One that takes more than a few seconds starts with
`if !testInOwnProcess(t) { return }` and then runs next to others.

`terraformCLI` (`routeros/provider_terraform_test.go`) runs Terraform itself
against the fake router, for what terraform-plugin-testing does not show: the
warnings, a plan by its values, an import, a second provider on the same state.
**Tests read what Terraform says as data, and never look for a text of
Terraform**, such as `1 changed` or `No changes`: that changes with its version.

```go
tf := newTerraformCLI(t).hiding("the-secret")
tf.apply(config).does("create " + test).quiet()
tf.plan(config).does() // No changes.
tf.plan(other).does("update "+test).changes(test, planned{"comment": {"a", nil}})
tf.plan(removed).warns(test, "goes off")
tf.applyFails(wrong).refuses(test, "cannot be removed")
```

- `does` compares all actions of a plan or an apply, and `because` the reason
  that Terraform gives for one, such as `tainted`.
- `changes` compares all attributes that a plan changes in a resource, and
  `includes` only the named ones. An apply does not say the values: `updates`
  plans first.
- `forcedBy` compares the attributes for which a plan replaces a resource.
- `warns` and `refuses` want exactly one warning or one error, with our text in
  its summary or its detail. `split`, `about` and `errors` are for a command
  that says more, and `quiet` for one that says nothing.
- `hiding` fails the test when Terraform says the secret, or when a plan has it
  in an attribute that is not sensitive. An apply says no values, only messages:
  such a test needs a plan as well.
- What only Terraform refuses, such as `prevent_destroy`, has one error without
  a text of ours. The test also shows that the plan works without that line.
- Where terraform-plugin-testing is enough (`plancheck`, `ExpectError`), use that.

`TestLifecycleCoverage` fails for a resource without `testLifecycle`.
`withoutLifecycle` has the exceptions: hardware that no test router has, and the
resources with a test from before `testLifecycle`. That list only gets shorter,
and `olderTests` has its length:
move a test when you change its resource. What the shared tests check for every
resource (`TestAccUnsettableFields`, `TestAccRefusedValues`,
`TestAccUpdateKeepsOtherFields`, `TestAccListAttributes`) needs no own step.

### Tests of device-mode features

RouterOS keeps containers off on a fresh router (device-mode). Turning them
on takes an update of `/system/device-mode` and a power cycle while that
update waits for it. `DEVICE_MODE=container` makes `make testenv-up` (and
`make check`) do both, which costs one more boot, and the test environment
then exports `ROS_DEVICE_MODE=container`. `TestAccContainerTest_basic`
and the other container tests skip without it (`testRequireDeviceMode`), and so do the ones of `/app`,
which RouterOS refuses then. An app stays off there: one that is on downloads its image. The image of the
container tests, `busybox`, needs no internet on the router: with `DEVICE_MODE=container`, `make testenv-up`
downloads it on the host from Docker Hub over the registry API, pinned by
the digest of its index (`busybox:1.38.0@sha256:850f8d5d...` in
`tools/testenv/container.go`) and checked against it and the digests of
its manifest, config and layers, for the platform of the router (`amd64`,
`arm64`). It caches it as a tar of an OCI layout
(RouterOS 7.26 refuses the older `docker save` one) in
`~/.cache/routeros-chr/containers/`, which needs no internet on the host
either once it is there, and has the router fetch it from the host after
the power cycle as `testenv-busybox-<digest>-oci.tar`, then checks its size on
the router. The test environment exports `ROS_TEST_CONTAINER_FILE` with
that name and the test creates the container with `file` from it. Without
the variable the test skips; with it but no such file on the router it
fails before it adds anything. A failed download is a notice of `up`;
`make check-container` fails then, because its test has to run
(`MUST_RUN=1`: a skipped test is a failure).

`TestAccContainerTest_remoteImage` pulls `library/busybox` with
`remote_image` instead (the pull, `latest` left out, another image forcing
a new container), so it needs internet on the router and runs only with
`ROS_TEST_INTERNET=1`:

```sh
make testenv-up DEVICE_MODE=container
make testacc RUN=TestAccContainer
ROS_TEST_INTERNET=1 make testacc RUN=TestAccContainer
make check-container VERSION=7.25.3   # CI runs this one
```

## make check

```sh
make check                              # every channel in parallel
make check CHANNEL=stable               # one channel (or VERSION=7.25.3)
make check CHANNEL=stable SHARDS=6 RUN='^TestAccIp'
make check-offline                      # step 1 alone, needs no router
make check-unit PART=1/2                # of that only the unit tests of the provider, or half of them
make check VERSION=7.25.3 PART=1/2 OFFLINE=0   # step 2 alone, with half of the tests
make check-plan PARTS=3                 # which router runs which test; starts none
```

1. `go build`, `go vet`, unit tests, `make examples`, `make schema-check`.
   `TOOL_TESTS=0` skips the unit tests of `tools/` (`go test ./tools/...`);
   CI does that, because `tool_testing.yml` runs them. The step is several jobs
   there, `make check-unit PART=1/2` and so on and `make check-static` for the
   rest, and the jobs with routers leave it out (`OFFLINE=0`).
2. `go run ./tools/testenv check` (`tools/testenv/check.go`) builds the test
   binary once. Without `CHANNEL` or `VERSION` it tests the newest release of
   every channel, all versions at the same time; a version shared by two
   channels runs once. Each version gets `SHARDS` routers (default 2, or 4
   for one version).
3. The acceptance tests are split over the shards by the time they take (see
   "Times of the tests" below), and each
   shard starts one fresh router, runs its tests and removes the router.
   `PART=1/2` splits them over twice the shards and runs those of the first
   half, `PART=2/2` the others; both together run every test once. CI has three parts.
   A check whose tests do not all have a result fails.
   Shard 1 (of part 1) also runs the smoke test after its tests. A shard whose router
   does not start, or whose test binary times out or crashes, counts as a
   failure. The routers are removed even when the run is interrupted.
   A router that does not start is started once more from a clean disk; one
   that fails twice is a failure. Under KVM the first start gets 90 s to
   answer (a healthy one needs about 26 s), the second and any start under
   emulation 300 s; `BOOT_TIMEOUT` sets both. A second start is counted in
   the summary line, and is a warning on the CI run. See "A router that does
   not start" below.
4. The summary prints one line per version:

   ```
   CHANNEL                VERSION    STATUS           TESTS
   long-term              7.24.8     ok               184 passed, 0 failed, 1 skipped in 412s; smoke test: OK
   stable                 7.25.3     ok               184 passed, 0 failed, 1 skipped in 405s; smoke test: OK
   testing,development    7.26rc2    fail (allowed)   183 passed, 1 failed, 1 skipped in 398s; smoke test: OK
   ```

   The exit status is 1 only when long-term or stable failed. The failing
   tests are listed below the table, and the logs stay in the directory the
   first line names (`OUT=` sets it).

A full run of all channels takes about 10 minutes on an M1 Max with emulated
CPUs (3 versions × 2 routers). With one channel and 4 routers it takes about
5 minutes.

### Times of the tests

`tools/testenv/times.txt` has the seconds each test takes in CI. They only
decide which router runs a test, so that all of them finish at about the same
time: the tests themselves come from the test binary. A new test needs no line;
it runs, and counts as an average one until the file is updated. Every new resource
adds a test, so a run has a notice when more than a tenth of the tests have no time.
In CI `make check` prints the time of each test, in the format of the file, and the
line of each shard has the time it took and the expected one. When these are
far apart, update the file from a run of all versions (the times of its arm64
and container jobs do not count; when a job ran on a slow machine, leave out the
lines of that version, or its tests seem longer than the others):

```sh
gh run view <run> --log -R forthal/terraform-provider-routeros | go run ./tools/testenv times
```

The unit tests of the provider are split over their jobs in the same way, by
`tools/testenv/unit_times.txt`. It has only the tests that take half a second or
more. Others need no line: they are spread evenly, so the tests of new resources
are, too. When the jobs "Unit tests" are far apart, update the file first; when one
still takes over five minutes, raise `UNIT_PARTS` in `module_testing.yml`:

```sh
gh run view <run> --log -R forthal/terraform-provider-routeros | go run ./tools/testenv unit-times
```

A job "x86" of a pull request takes about 10 minutes. When it takes more than
15 with an up-to-date file, raise `PARTS` in `module_testing.yml`, and count the
jobs first ("Selected tests in CI" below has their number). `TESTACC_TIMEOUT` ends the
tests of a router after 30 minutes. The summary then names the tests that were running,
with their time, and those that had no time left: a few seconds mean that the tests are
too many for the router, many minutes that one hangs.

One test cannot be split, so one that takes longer than a router's share (about
seven minutes) holds up the whole run. Make it several tests then, as
`TestAccListAttributes_1` to `_3`.

### A router that does not start

`make check` prints the end of the log of the failed start and keeps, in its
log directory, `shard-<n>.start-<m>.up.log` and the router's
`console.log` and `proxy.log` of that start. The log says:

- every change of what the REST probes got while waiting, and in the error
  their number and the last answer: `refused`, `reset` or `closed` (nothing
  listens on the router yet), `timeout` (nothing answers at the router's
  address), `HTTP <status>`;
- whether QEMU's own port answers without the proxy;
- a session on the serial console (`console.sock` next to `console.log`):
  interfaces with their MAC addresses, DHCP client, addresses, ARP,
  services, packages, a ping of the host and the router's log. Only `ether1`
  (`52:54:00:12:34:56`) has forwarded ports, so the DHCP client has to be on
  it.

`proxy.log` has the connections the router never answered on.

Two causes are known, and handled without a second start:

- On its first boot RouterOS adds a DHCP client, and 7.26rc2 puts it on
  `ether2`, `ether3` or `ether4` in about 5 of 100 boots (7.24.8 did it once
  in CI). A router that has
  not answered after 40 s under KVM (90 s under emulation) has it moved to
  `ether1` over the serial console.
- The first lookup after a boot sometimes gets the answer of the request
  before it. It is asked again.

Both are notices below the summary of `make check`, and on the CI run, so it
shows when they become frequent.

## CI

These workflows test the code and docs of pull requests to `main` and
`devel`:

- `.github/workflows/tool_testing.yml` ("Tool tests") runs `go vet` and
  `go test ./tools/...` and checks the workflows with `actionlint`, in one
  short job, when a pull request changes `tools/`, `routeros/`, `AGENTS.md`
  (its table of helpers), `go.mod`, `go.sum` or a workflow. None of it needs a router or depends on the architecture.
- `.github/workflows/docs.yml` ("Docs") runs `make docs` and fails when that
  changes, adds or deletes a file, when a pull request changes the provider,
  `docs/`, `templates/`, `examples/` or what generates them. It finds generated files that are out of date;
  whether a description is true is for the review.
- `.github/workflows/lint.yml` ("Lint") runs `make lint` against the base
  branch when a pull request changes Go code, `go.mod`, `go.sum`,
  `.golangci.yml`, `tools/helpers` or the `Makefile`.
- `.github/workflows/govulncheck.yml` ("Vulnerabilities") runs
  `make vulncheck` when a pull request changes `go.mod` or `go.sum`, and on
  `main` every Monday, because new vulnerabilities are published while the
  code stays the same.
- `.github/workflows/module_testing.yml` ("Acceptance tests") runs
  `make check` on RouterOS CHR when a pull request changes the provider,
  the examples, the `Makefile`, `go.mod`, `go.sum` or the tools the tests on a
  router use (`tools/testenv`, `tools/schema_changes`,
  `tools/internal`). A change to `tools/ci` alone does not start it, and
  it skips the tool unit tests (`make check-static TOOL_TESTS=0`).
- `.github/workflows/terraform_versions.yml` ("OpenTofu and older Terraform")
  runs `make examples` and the unit tests of the provider with the newest
  OpenTofu, with OpenTofu 1.10 and with Terraform 1.10, one job each, when a pull
  request changes the provider, the examples, `tools/testenv`, `go.mod` or
  `go.sum`. Certificates and Safe Mode are left out: they take long, and do not
  depend on Terraform.
- A new push to a pull request cancels the older acceptance run. Runs on
  `main` wait in line instead, so a manual run and one started by the
  release watch never cancel each other.

The acceptance tests' first job resolves the version behind each channel and drops
duplicates. Each remaining version then gets four x86 jobs on `ubuntu-latest`
with KVM: `1/3`, `2/3` and `3/3` run `make check VERSION=<version> OFFLINE=0` with
`PART=1/3` and so on, on four routers each, and `container` runs
`make check-container`. The jobs without a router run once for all versions:
`Unit tests 1/2` and `2/2` (`make check-unit`), and `Examples and schema`
(`make check-static`).
Jobs for long-term and
stable must pass, and jobs for testing and development may fail. A fifth job per version, `arm64`,
runs `make check-arm64 VERSION=<version>` on an x86 runner with an emulated
arm64 router. The
`Acceptance result` job fails when any long-term or stable job, or one without a router, failed, so
it is the check to require before merging. The logs of a failed job, and of
one with a router that needed a second start, are
uploaded as an artifact. The job log has the output of each failed test below
its `--- FAIL` line, cut to 40 lines a test and 400 a version, with
private keys, passwords and tokens masked. A shard also fails when its test
binary ended without `PASS` or a test has no result, whatever its log says. QEMU comes from the
Actions cache, and from apt when it is not there
(`.github/actions/install-qemu`). Any job can be repeated locally with the same
command. The summary of each run has a table of the jobs with tests: channel,
version, architecture and result, and the one without a router.

### Selected tests in CI

While you work on a change, CI can run only the tests you name, on several
RouterOS versions, without a router of your own. Push the branch, then:

```sh
make ci-test RUN='^TestAccIpPoolTest'                          # long-term, stable and testing
make ci-test RUN='^TestAccIpPoolTest' RELEASES=stable,7.24.8   # these channels or versions
```

This starts `.github/workflows/selected_testing.yml` ("Selected tests") on the
pushed commit of the branch, with `gh workflow run`, and prints the address of
the run. The number at its end is the `<run>` here:

```sh
gh run watch <run> --exit-status -R forthal/terraform-provider-routeros   # waits; fails when the run fails
gh run view <run> -R forthal/terraform-provider-routeros                  # jobs, warnings and notices
gh run view <run> --log-failed -R forthal/terraform-provider-routeros     # why it failed
gh run download <run> --dir logs -R forthal/terraform-provider-routeros   # all logs, also of tests that passed
```

- **It does not replace the acceptance tests of the pull request.** The full
  run and the review stay required before a merge to `main`. The run is named
  "Selected tests: ...", it does not count for the README badge or the release
  watch, and its times do not go into `times.txt`.
- `RUN` is a regular expression for the names of the tests, as for
  `go test -run`, but without subtests: letters, digits and
  `_^$|()[]?:.*+\-`. When no test matches, the run fails.
- Each version gets one x86 job with one to four routers, by the times of the
  tests. Tests ending in `_arm64` get an arm64 job instead, and with a test
  that has `Container` in its name, or `TestAccAppTest_basic`, the x86 routers have device-mode
  `container=yes`. Unit tests, docs, the examples and the smoke test do not run.
- Every failure fails the run, on testing too: it is there to show it.
- The end of the log of each job lists the skipped tests and subtests with the
  reason, and the run has a notice of them. When nothing but skipped tests is
  left, the status is `nothing tested` and the run has a warning, but it is
  green: **read the warnings of a green run**. A test for a newer RouterOS is
  skipped on the older ones like that. A test that returns early without
  `t.Skip` counts as passed; its log says so, if anything does.
- `ROS_TEST_ALL_PAIRS=1` is set, so the long tests of "Fields that hide other
  fields" run when they are selected.
- Runs do not wait for each other or cancel each other, on one branch either.
  But GitHub runs at most 20 jobs at a time for the account (Free plan), and the
  others wait. The checks of one pull request take up to 21 of them with three
  RouterOS versions, 23 when it changes `go.mod`. A run of selected tests takes one
  for each version, three by default, and one more for each version only when the
  selection has `_arm64` tests next to others. So name only the versions you need
  while others work, and cancel a run you no longer need (`gh run cancel`).
- The runs read the Actions cache of `main` and save nothing: it is limited to
  10 GB for the repository, and each branch would have a copy of its own. What
  `main` does not have is downloaded every time: the image of an older RouterOS,
  and often the QEMU packages, whose cache is new with every runner image (about
  weekly), while `main` runs once a week and for new releases. apt usually takes
  less than half a minute for them, but many minutes when its mirror is slow.
- The branch needs the workflow: merge `main` into one that is older. A pull
  request that changes the workflow, `tools/testenv/select.go` or the actions
  that prepare a router runs it with one test of each kind on stable.

`go run ./tools/testenv select` makes the jobs; with `RUN` and `RELEASES` set
it prints them locally and starts nothing.

### New RouterOS releases

`.github/workflows/routeros-release-watch.yml` runs the acceptance tests on
`main` when MikroTik publishes a new release, which also keeps the README
badge (runs of `module_testing.yml` on `main`) current. MikroTik has no
webhooks, and its RSS feeds have no testing channel, so the watcher reads
`https://upgrade.mikrotik.com/routeros/NEWESTa7.<channel>` of the four
channels every hour, at minute 17, like `make testenv-versions`.

- The ISO week and the four versions form a key, for example
  `2026-W52: long-term 7.24.8, stable 7.25.3, testing 7.26rc2, development 7.26rc2`.
  The watcher starts `module_testing.yml` on `main` (`workflow_dispatch`)
  with the key as the run name: `Acceptance tests (<key>)`. Comparing the
  names of two runs shows what changed.
- The run history is the only state: when no dispatched run of
  `module_testing.yml` on `main` has the key in its name, the watcher starts
  one. A release whose tests fail is tested once, not every hour; after a
  fix, start the tests by hand.
- The week in the key starts one control run at the beginning of every week
  (Monday, UTC), release or not, so while the schedule is active the badge
  shows a result at most about a week old.
- When MikroTik or the GitHub API cannot be read after retries, the run
  fails and starts nothing; the next hour tries again.
- Only a scheduled or manual run on `main` starts the tests, from a
  separate job that alone has `actions: write`; the job that reads has
  `actions: read`. A manual run with `dry_run`, a run on another branch and a
  pull request that changes the watcher only write to the run summary what
  they would do.
- The logic is `go run ./tools/ci watch` (`tools/ci`, with unit tests); run
  without Actions it prints the same report and starts nothing. The table in
  the summary of an acceptance run comes from `go run ./tools/ci summary`.
- Start it by hand from the Actions tab (*RouterOS release watch*, *Run
  workflow*) or with
  `gh workflow run routeros-release-watch.yml -R forthal/terraform-provider-routeros`.
- GitHub turns off scheduled workflows in a repository without activity for
  60 days (the Actions tab then offers to turn it back on), and may delay or
  drop scheduled runs under load.

### The report about a new release

`make routeros-news` writes what a RouterOS release changes for the provider, as
input for a person or an LLM that works in this repository: new, changed and
removed menus and arguments, and for each a task with its files, its commands
and when it is done. It needs no router and no Docker, only the published
schemas:

```
make routeros-news                                 # testing and the release before it
make routeros-news RELEASE=7.25.3:7.26rc4          # any two
make routeros-news RELEASE=7.25.3:7.26rc4 ONLY='/interface/bonding esi'
```

`ONLY` leaves one menu or one argument, and still has all that its task needs:
give that to an LLM, one task at a time. What the report holds, and how to
correct it, is in `tools/schema_changes/README.md`, "The report about a new
release".

- The release watch starts `.github/workflows/routeros-news.yml` for each new
  release. The report is the summary of the run, and as Markdown and JSON the
  artifact `routeros-news-<version>`.
- tikoci/restraml publishes the schema of a release hours or days later. Until both
  trees (x86 and arm64) are there the watch writes that the report waits, and the
  next hour looks again. The acceptance tests do not wait for it.
- The watch compares a release with the newest one before it that has a report,
  and not with the newest one that has a schema: so the changes of a release whose
  schema came after the next release, or never, are in the next report. With no
  report before it, and by hand without `old`, it is the newest one before it that
  there is data for.
- An artifact `routeros-news-<version>` of a run on `main` means that the release has its
  report, also once the artifact has expired.
- A report that fails, or runs into its time limit, leaves
  `routeros-news-failed-<version>` with the log. The run of the watch is red, once,
  which is how the maintainer hears of it; the acceptance tests have a job of their
  own and start all the same. The watch does not start that report again, and no later one builds on
  it: after a fix start it by hand, with the `old` that the summary of the watch named.
  Only when a run breaks before the report starts (the checkout, the download of Go) is there no
  artifact, and the next hour tries again.
- By hand: `gh workflow run routeros-news.yml -R forthal/terraform-provider-routeros -f new=7.26rc4 -f old=7.25.3`.
- The workflow can only read. It opens no issue and no pull request, and calls no
  LLM. What becomes of the report is for a person.

## Test routers

`tools/testenv` (`go run ./tools/testenv`, or the `make testenv-*` targets)
runs RouterOS CHR in QEMU:

- **Image**: downloaded from download.mikrotik.com, checked against the
  published sha256, and cached in `~/.cache/routeros-chr/<version>/`.
- **Disposable**: each router runs on a qcow2 overlay of the cached image,
  so every `up` starts from factory state. `down` deletes the overlay.
- **Packages**: `up` installs `container`, `wireless`, `user-manager`,
  `zerotier`, `iot`, `rose-storage` and `tr069-client` by default. They come from MikroTik's `all_packages` zip for
  that version, which is checked and cached the same way as the image. A
  default package that does not exist for the architecture is skipped
  (zerotier is arm64 only). `PACKAGES=none` skips all of them,
  `PACKAGES=a,b` picks others, and `PACKAGES=all` installs everything except
  the hardware drivers (wifi-qcom, switch-marvell, extra-nic; wifi-qcom
  also conflicts with `wireless`). Installing packages costs one reboot, about 35 s.
- **Device-mode**: `DEVICE_MODE=container` (comma-separated features) turns
  them on with a power cycle of the VM; see "Tests of device-mode features".
  With `container` the router also gets the image of the container test,
  cached in `~/.cache/routeros-chr/containers/`.
- **Several at once**: every router has a `NAME` (default: the directory
  name, so each git worktree gets its own) and its own block of 10 ports on
  127.0.0.1. `make testenv-list` shows them.
- **Proxy**: QEMU's user-mode networking resets connections opened at the
  same moment. A small proxy (`testenv proxy`, started by `up`) serves the
  router's ports and lets new connections through one at a time.
- **Provisioning**: over REST after boot: certificate, `www-ssl` and
  `api-ssl` services, and the objects the tests expect (bridge, pool,
  WireGuard interface, interface list).
- **Speed**: KVM when `/dev/kvm` is usable, otherwise CPU emulation (macOS):
  a router is ready in about 25 s, or about 60 s with packages.

## Working on a test

```sh
make testenv-up CHANNEL=stable              # one router for this checkout
make testacc RUN='^TestAccIpPoolTest_basic$'
eval "$(make -s testenv-env)"               # or export ROS_* and run go test yourself
TF_ACC=1 TF_LOG=DEBUG go test ./routeros -run '^TestAccIpPoolTest_basic$' -v
make smoke
make testenv-down
```

- `TF_LOG=DEBUG` shows every request the provider sends and the router's
  answers.
- To look at the router itself, open REST in a browser or with curl
  (`curl -k -u admin: https://127.0.0.1:<port>/rest/ip/pool`, port from
  `make testenv-list`). To see a menu's parameters, use
  `POST /rest/console/inspect` with `{"request":"child","path":"ip,pool,add"}`.
- A test that leaves the router changed (renames an interface, changes a
  global setting) has to restore it, so the tests that run after it on the
  same router still pass. See `testAccInterfaceEthernetRestoreConfig`.
- Version-specific checks: `testCheckMinVersion` and `testCheckMaxVersion` in
  `routeros/provider_test.go`. Use them only for a difference between the
  supported channels, for example a feature new in testing.
