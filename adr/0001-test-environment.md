# ADR-0001: Test environment — RouterOS CHR in QEMU, locally and in CI

**Status:** Accepted
**Date:** 2026-12-19
**Deciders:** forthal
**Amended:** 2026-12-19 — `tools/testenv` is a Go program, not a shell script
(decision 1); the test runner, smoke test and examples check are `testenv`
commands too (`check`, `smoke`, `examples`), so the suite needs no bash or
python.
**Amended:** 2026-12-20 — CI also runs the arm64-only tests on arm64 CHR
(decisions 2, 3, 10 and 11); `make check` runs the whole suite with
`ROS_STRICT_SCHEMA=1` (decision 13); the full list of targets and settings is in
decision 12; blocking failures are a maintainer rule that GitHub does not
enforce (decision 11).
**Amended:** 2026-12-21 — CI also runs on `main` when MikroTik publishes a
new release, and once a week (decision 10); the run summary lists each job's
result; tool unit tests run in their own workflow, and the CHR matrix only
for the tools it uses. Maintained libraries are preferred to custom code;
the standard library alone is no longer a rule (decision 1).
**Amended:** 2026-12-23 — the tests are split over the routers by their time,
and in CI over two jobs a version (decision 10); MikroTik's own container
image was tried and is not used (option D).
**Amended:** 2026-12-23 — a third workflow checks that the generated docs are
up to date (decision 10).
**Amended:** 2026-12-23 — static analysis: golangci-lint and govulncheck in
CI, a check that resources use the shared helpers, and an optional pre-commit
hook (decision 14).
**Amended:** 2026-12-24 — CI can run selected tests while a change is being
worked on (decision 10).
**Amended:** 2026-12-28 — three x86 jobs a version instead of two, and less work
for Terraform in the common test of a resource (decision 10).

## Context

The provider has 185 acceptance tests (`TestAcc*`), each run twice: over the
binary API (`apis://`, port 8729) and over REST (`https://`, port 443). They
need a real RouterOS instance.

Today:

- CI (`.github/workflows/module_testing.yml`) runs RouterOS 7.12, 7.15 and 7.16
  only, using a third-party image `vaerhme/routeros` (amd64 only, newest tag
  7.22, not under our control). 7.25 — the current stable — is never tested.
- There is no documented way to run the tests locally.
- `.github/scripts/setup_routeros.go` prepares the router (self-signed cert,
  `www-ssl`, `api-ssl`, `bridge`, pool `dhcp`, `wg1`, interface list `list`)
  but dials port 8728 hard-coded.
- The test harness drops any port from `ROS_HOSTURL`
  (`reHost` in `routeros/provider_test.go`), and
  `routeros/mikrotik_client_transport_test.go` hard-codes 8728/8729. So only one
  router per host, on default ports, is possible.
- Tests reference `ether1`–`ether4`, so the router needs four NICs.

We want: each contributor can start a clean router of any RouterOS version in
seconds; several isolated routers at once (one per work session / git
worktree); and CI running the same setup, so a local pass means a CI pass.

Main development machine: Apple Silicon (M1 Max, 64 GB), macOS, QEMU 11.2.

### Measurements (2026-12-19, CHR 7.25.3, M1 Max, QEMU 11.2, 2 vCPU, 1 GB)

| Variant | Boots? | REST ready | REST call (PUT/GET/DELETE avg) | cert add+sign |
|---|---|---|---|---|
| arm64 CHR, HVF (`-accel hvf -cpu host`) | **No** — kernel panic "No working init found" within 0.1 s, reboot loop | — | — | — |
| arm64 CHR, TCG (`-cpu cortex-a72`) | Yes | 25 s | 26.3 ms | 3.2 s |
| x86_64 CHR, TCG (`-cpu max`, q35) | Yes | 25 s | 22.2 ms | 1.2 s |

The HVF failure happens on the same image that boots fine under TCG with a
Cortex-A72 model, which points at a CPU feature the hardware lacks. Our
hypothesis is 32-bit (AArch32) userland binaries in RouterOS: Apple Silicon has
no AArch32 support. Confirmed on 7.25.3 (2026-12-20): under TCG with
`-cpu a64fx`, a CPU without AArch32, the image panics the same way, while
`-cpu cortex-a72` boots it. HVF on Apple Silicon can therefore never run
arm64 CHR, whatever the QEMU settings.

A sample of 22 acceptance subtests (bridge, VLAN, IP pool, DHCP server, …) ran
in about 30 s against x86_64/TCG. 16 passed; 6 failed with what look like real
7.25 incompatibilities (`priority` on bridge port rejected, DHCP server plan not
empty after apply) plus one `write: broken pipe` on a REST call to be explained.
Extrapolated, a full run takes roughly 5–10 minutes per router.

## Decision

1. **One tool starts routers everywhere**: `tools/testenv`, a Go program using
   only the standard library (`go run ./tools/testenv`, invoked via
   `make testenv-up` / `testenv-down` / `testenv-env` / `testacc`). It runs
   QEMU directly — no container, no third-party image. A first version was a
   bash script; Go replaced it because it behaves the same on macOS and Linux
   (no bash 3.2 vs 5 or BSD vs GNU tool differences), talks
   JSON to the REST API instead of matching text, is unit-tested, needs no
   `curl`/`unzip`/`sha256sum`, and is the language of the rest of the repo.
   *Amended 2026-12-21:* using only the standard library is not a goal.
   Where a standard, maintained library does the job (for example
   `sethvargo/go-githubactions` for outputs and the run summary,
   `google/go-github` for the GitHub API, `hashicorp/go-retryablehttp` for
   retries), the tool uses it instead of custom code; custom code is for what
   is specific to this project. The CI steps in `tools/ci` (decision 10)
   use these three.
2. **Guest architecture: x86_64 CHR by default**, arm64 CHR as an option
   (`ARCH=arm64`) for arm64-specific behaviour. x86_64 matches the main CI
   jobs and was the faster of the two under emulation.
   *Amended 2026-12-20:* CI also runs the arm64-only tests (names ending in
   `_arm64`) and the smoke test on arm64 CHR, one job per version
   (`make check-arm64`).
3. **Acceleration chosen automatically**: KVM when `/dev/kvm` is usable
   (Linux, CI) and the guest architecture is the host's, otherwise TCG (so
   arm64 CHR on an x86 runner uses TCG). HVF is not used (see measurements).
   `ACCEL` overrides the choice.
4. **Images** come from `download.mikrotik.com/routeros/<ver>/`, are checked
   against MikroTik's published `.sha256`, and cached read-only in
   `~/.cache/routeros-chr/<ver>/` (CI: `actions/cache`).
5. **Every instance is disposable**: a qcow2 overlay on the cached image, so a
   new router starts from factory state in seconds and nothing leaks between
   runs. State lives in `~/.cache/routeros-chr/instances/<name>/`.
   *Amended 2026-12-22:* `testenv check` starts a router that did not get
   ready once more from a clean disk, and says so in the result; a version
   that never starts still fails. Under KVM the first start gets 90 s instead
   of 300 s: a healthy one answers after about 26 s, and the 12 first boots
   that failed in CI until then (all 7.26rc2 on x86) had not answered after
   300 s. The serial console is a socket too, on which `up` asks a router
   without network for its state. In a loop of 1123 first boots of 7.26rc2 in
   CI, 55 routers had the DHCP client RouterOS adds then on `ether2`,
   `ether3` or `ether4` instead of `ether1`, with the links of these down
   too; an acceptance run had one such router of 7.24.8. When a router is slow to answer, `up` moves the client to `ether1`
   over the console.
6. **Several instances at once**: each instance has a name (default: current
   worktree directory name) and a block of host ports
   (`base+0` → 80, `+1` → 443, `+2` → 8728, `+3` → 8729, `+4` → 22). The base is
   derived from the name and stored in the instance directory.
7. **Network: QEMU user-mode networking, forwarded to 127.0.0.1 only.** The
   test router has `admin` with an empty password; it must never be reachable
   from the LAN. Four virtio NICs give `ether1`–`ether4`; only `ether1` has
   forwarded ports.
   *Amended 2026-12-19 (baseline run):* libslirp resets one of two
   connections opened at the same moment (a capture of the guest NIC shows
   the router answering both and slirp sending RST), and the provider opens
   connections in parallel. QEMU therefore forwards to internal ports
   (`base+5`…`base+9`), and a small proxy started by `up` (`testenv proxy`,
   stdlib only) serves the public ports `base+0`…`base+4`, letting one new
   connection through at a time until it has carried the router's first
   reply. A port block is now 10 ports.
   *Amended 2026-12-19:* `up` also installs extra packages (default
   `container`, which `routeros_interface_veth` needs; `PACKAGES=none` skips
   it). The `.npk` is checked against MikroTik's sha256, cached next to the
   image, fetched by the router from the host (`10.0.2.2`, served on
   127.0.0.1 only while it downloads) and activated by a reboot (about +30 s
   per router). Device mode is untouched by default: veth works without
   `container=yes`. *Amended 2026-12-20:* `DEVICE_MODE=container` turns on
   container device-mode (an update plus a power cycle), for the container
   tests.
   *Amended 2026-12-19 (support policy):* packages now come from MikroTik's
   `all_packages-<arch>-<version>.zip` (one sha256-checked download per
   version, about 10 MB), and the default set is `container`, `wireless`,
   `user-manager`, `zerotier`. A default package missing on an architecture
   is skipped. `PACKAGES=all` installs everything but hardware drivers.
   *Amended 2027-01-01:* the default set also has `iot`, `rose-storage` and
   `tr069-client`, for the resources of MQTT, of disks and the synchronization
   of files, and of TR-069.
   *Amended 2026-12-24 (trial):* on x86_64 `ether3` is an Intel E1000 instead,
   which has the link modes of a copper port, so that `advertise` of
   `routeros_interface_ethernet` can be tested on CHR too. The cards are added
   in the same order, so the names should stay the same. The first CI run with
   it has to confirm both; if it does not, this is reverted.
   *Amended 2026-12-24 (trial ended):* the E1000 stays. In the CI of pull
   request #73 it kept the name `ether3`, and `TestAccListAttributes_2`, which
   tests `advertise` there, passed on 7.24.8, 7.25.3 and 7.26rc4.
8. **Provisioning over REST** with the port as a parameter, replacing the
   hard-coded port in `setup_routeros.go` (the commands stay the same).
9. **Test harness accepts non-default ports**: optional `ROS_TEST_REST_PORT`,
   `ROS_TEST_API_PORT` and `ROS_TEST_APIS_PORT` (defaults unchanged), including in
   `mikrotik_client_transport_test.go`. Small change; it could be offered
   upstream if the fork's maintainer decides to (ADR-0002).
10. **CI runs the same tool** on `ubuntu-latest` (x86_64 with KVM).
    *Amended 2026-12-20:* each version gets an x86_64 job (`make check`) and
    an arm64 job (`make check-arm64`, under TCG); a final job, "Acceptance
    result", collects them. CI runs on pull requests to `main` and `devel`
    that change the provider, tools, examples, `go.mod`, the `Makefile` or the
    workflow, not on Markdown-only changes. A job may take 40 minutes;
    `TESTACC_TIMEOUT=20m` stops a hanging test binary first with a stack dump,
    and logs are uploaded after a failure or a timeout.
    *Amended 2026-12-21:* pull requests alone never tested `main`, so a new
    RouterOS release went untested until the next pull request, and the
    README badge (`module_testing.yml` on `main`) had no runs.
    `.github/workflows/routeros-release-watch.yml` reads the four
    `NEWESTa7.<channel>` files (decision 11) every hour. The ISO week and
    the versions form a key; when no run of `module_testing.yml` dispatched
    on `main` has it in its name, it starts the acceptance tests on `main`
    with `workflow_dispatch` and the key in the run name. The run history is
    the only state, so a failing release is not retested every hour, and the
    week in the key gives a control run every Monday. An Actions cache entry
    as the state was rejected: the repository's cache is at its 10 GB limit,
    and an entry that is never restored is the first to be evicted. It is a separate workflow because a
    schedule inside `module_testing.yml` would add an empty, green run every
    hour, and the badge would hide a real failure behind them. MikroTik's
    RSS feeds were not used: they have no testing channel, and the
    development feed lags (7.26beta8 while the channel was at 7.26rc2).
    The run summary of `module_testing.yml` has a table of channel,
    version, architecture and result of every job. Both are a separate Go
    command, `tools/ci` (`watch`, `summary`), with unit tests and built on
    maintained libraries (decision 1), not shell in the workflows; it shares
    the channel lookup with `testenv` (`tools/internal/channel`).
    The unit tests of `tools/` and `actionlint` run in their own short
    workflow, `tool_testing.yml`, on pull requests that change `tools/`,
    `routeros/`, `AGENTS.md` *(added 2026-12-23, for `tools/helpers`)*,
    `go.mod` or a workflow. The CHR matrix runs only for the tools the tests
    on a router use (`tools/testenv`, `tools/schema_changes`,
    `tools/internal`), not for every change under `tools/`, and its jobs
    skip the tool unit tests (`make check TOOL_TESTS=0`): a CI step or unit
    test does not depend on the router or the architecture. `tool_testing.yml`
    runs them as if on `main` (`GITHUB_REF=refs/heads/main`), so a test that
    reads the run's own Actions variables fails on the pull request, not on
    `main`. Runs of `module_testing.yml` on `main` wait in line instead of
    cancelling each other (`cancel-in-progress` only for pull requests): a
    cancelled run would keep the name the watch looks for, and that key
    would go untested until the next week.
    *Amended 2026-12-23:* a third workflow, `docs.yml`, runs `make docs` on
    pull requests that change the provider, `docs/`, `templates/` or
    `examples/`, and fails when a generated file changes.
    *Amended 2026-12-23 (time):* an acceptance run took 26 minutes. The four
    routers of a version were done after 11, 12, 16 and 18 minutes, because the
    tests were dealt out in turn, and one of them, `TestAccListAttributes`,
    alone took six to nine; 125 s of unit tests ran first, in each job; and apt
    needed 90 to 110 s for 20 MB of QEMU when its mirror was slow (10 to 25 s
    otherwise). Now:
    - `testenv check` splits the tests by the time they took in CI
      (`tools/testenv/times.txt`), the longest first, each to the router with
      the least to do. The list of tests still comes from the test binary: a
      time that is missing or wrong costs time, never a test.
    - Each version has two x86 jobs, `PART=1/2` and `PART=2/2`, with four
      routers each. Both compute the same split of the same commit and take
      their part of it. The container test is a third job, and what needs no
      router (`make check-offline`) runs once for all versions. "Acceptance
      result" needs all of them. More routers on one runner were not an
      option: it has four CPUs, and each router has two.
    - *(added 2026-12-25)* The unit tests have jobs of their own, split by their
      times in the same way (`make check-unit PART=1/2`), and examples and
      schema another one (`make check-static`). The common test of each resource
      also runs on a fake router there, so they grow with every resource that
      uses it: they took over ten minutes with the new steps. Terraform now gets
      only the resources that a test names, which halves the CPU time.
    - `TestAccListAttributes` is three tests with a third of its table each.
    - The QEMU packages come from the Actions cache, with a checksum, and from
      apt when they are not there (`.github/actions/install-qemu`). Fewer
      packages are not possible (the rest are dependencies), and QEMU out of
      `mikrotik/chr` would be a larger download, for Alpine's C library.
    - Measured with runs started by hand, which also try all pairs of fields:
      29 minutes before, 13 after, with the same 80 minutes of runners. The
      longest x86 job took 28 minutes before (7.26rc4) and 12 after (7.24.8,
      on a slow machine; the others took 8 to 10). A pull request leaves the
      pairs out; its run is not measured yet.
    - A run has up to 15 jobs at the same time (four for each of three
      versions, and three without a router; one of those until 2026-12-25), 19
      when all four channels have
      versions of their own. A pull request that changes the provider starts
      four short jobs besides (generated docs, tool tests, lint, Go cache),
      and one that changes `go.mod` six (also govulncheck and the check of the
      release watch): 19 or 21 jobs with three versions, 23 or 25 with four.
      GitHub runs 20 jobs at a time for an account on the Free plan
      and 40 on Pro (docs.github.com, "Actions limits", read 2026-12-24), and
      the others wait. So on Free one pull request fits with three versions,
      but for one job when it changes `go.mod`.
      With four, three to five of its jobs wait until a short one is done, and
      the jobs of a second pull request at the same time wait for the first.
    *Amended 2026-12-24:* CI can also run only the tests that a change needs,
    started by hand on a branch (`make ci-test`). Before, a change was tested on
    the one hardware test router, by one person at a time, or by a full run.
    - It is a workflow of its own, `selected_testing.yml`, not an input of
      `module_testing.yml`: the badge and the release watch read the runs of
      that file, and a run of a few tests must not count there. A pull
      request that changes it runs it with a few tests: `gh workflow run` finds
      a workflow that is not on `main` yet only after it has run once.
    - `testenv select` checks the two inputs and turns them into jobs: one for
      each version, a second one only for arm64 tests. The jobs get the names
      of the tests it found, never the regular expression, so what is typed
      into the input does not reach a shell or make.
    - No matching test fails the run. When all tests are skipped, it is a
      warning with the reasons and not a failure: a test for a newer RouterOS
      is skipped on the older channels.
    - The steps before `make check` are shared with `module_testing.yml`
      (`.github/actions/prepare-router`), but a run of selected tests only
      restores caches. The cache of the repository was over its limit of 10 GB:
      `go-mod-cache.yml` saved 1.1 GB for each pull request that no workflow
      read. It is removed, so a pull request has one job less than counted
      above: 16 or 18 with three versions, 20 or 22 with four.
    *Amended 2026-12-28 (time):* the x86 jobs of a pull request had grown to 15 to
    22 minutes, and in one run the tests of two routers reached the limit of 20
    minutes. The suite had 492 tests instead of 317, and 187 of them had no time in
    `times.txt`: they counted as average ones, 8 s, and took 19 s. Now:
    - Three x86 jobs for each version instead of two, and a limit of 30 minutes
      for the tests of a pull request (`TESTACC_TIMEOUT`; 50 for the job).
    - `times.txt` has every test again, and a run says when more than a tenth of
      the tests have no time.
    - Less work for the four CPUs of a runner: the common test of a resource gives
      Terraform only the resources that it names, on a router too, and the test
      binary and Terraform run with `GOGC=400`. The tests of a version took 78
      minutes together instead of 124.
    - The longest test takes 3 minutes and a router has 6.5 of tests, so no test
      had to be split.
    - A run that reaches the limit names the tests that were running and those
      that had no time left, instead of the stacks.
    - Measured on a branch, without the pairs of fields, as in a pull request:
      two runs took 12.5 and 13 minutes instead of 24 and 28, their x86 jobs 8.5
      to 11.5, and all jobs together 121 and 128 instead of 153 and 148. The runs
      before were of two other branches, with 492 and 508 tests; the two after had
      485. With the new times the routers of a job ended within a minute and a
      half. The first run of a pull request took 16.5 minutes: one job waited four
      minutes for the Ubuntu packages of QEMU, and the others took 9 to 11.5.
    - The price is three more jobs at the same time, up to 18 for three versions
      and 21 with the other checks of a pull request (23 when it changes
      `go.mod`), so one to three short ones may wait on the Free plan, and more
      when two pull requests run at once. The minutes of runners do not grow with
      the parts, but for about two in each job to prepare and to start the
      routers. By the new times, two parts would take about 13 minutes a job
      today, but every group of new resources adds some 20 tests. Four parts would
      be 24 jobs, and most of a second pull request would wait.
11. **Versions come from MikroTik's release channels, not from a hand-kept
    list.** MikroTik publishes the newest version of each RouterOS 7 channel at
    `https://upgrade.mikrotik.com/routeros/NEWESTa7.<channel>` (first field of
    the response). Channels: `long-term`, `stable`, `testing`, `development`.
    On 2026-12-19 they resolved to 7.24.8, 7.25.3, 7.26rc2 and 7.26rc2.
    - `CHANNEL=<name>` resolves to a version at start-up; `VERSION=<x.y.z>`
      pins one exactly (for bisecting or reproducing a report).
    - The CI matrix is the four channels, resolved in a first job and
      de-duplicated (today `testing` and `development` are the same build).
    - `long-term` and `stable` failures block a merge; `testing` and
      `development` run as non-blocking early warnings. *Amended
      2026-12-20:* this is the maintainer's rule; GitHub does not enforce it.
      A required status check or a pull-request rule on `main` would also
      block the release job's push of the release commit, and a personal
      repository cannot let GitHub Actions bypass a ruleset (ADR-0004).
    - *Amended 2026-12-19:* no older versions are supported beyond the
      channels, and the code keeps no workarounds for them (TESTING.md,
      "Supported versions"). `make check` runs all channels in parallel
      (`testenv check`).
    - The resolved version is printed in every run and exported as
      `ROS_VERSION` (numeric), so the version-gated tests
      (`testCheckMinVersion`) see the real version. `ROS_VERSION_FULL` keeps a
      pre-release suffix, `ROS_ARCH` lets arm64-only tests skip on x86_64,
      and `ROS_DEVICE_MODE` names the device mode.
12. **Everything is runnable and visible by hand.** The `Makefile` already
    exists, so it is the entry point (no new tool such as Taskfile). Each
    target prints the QEMU command and the versions it uses; CI calls the same
    targets, so a CI run can be repeated locally line by line:

    | Target | Does |
    |---|---|
    | `make testenv-versions` | Prints the version behind each channel |
    | `make testenv-up [CHANNEL=stable \| VERSION=7.25.3] [ARCH=x86_64\|arm64] [NAME=…]` | Downloads/verifies the image if needed, boots, provisions, waits until ready |
    | `make testenv-env [NAME=…]` | Prints the `export ROS_*` lines for that router |
    | `make testenv-list` | Running routers: name, version, ports |
    | `make testacc [NAME=…] [RUN=regex]` | Runs acceptance tests against the router |
    | `make testenv-down [NAME=…]` | Stops the router and deletes its overlay |
    | `make check [CHANNEL=… \| VERSION=…]` | *(added)* Builds, vets, runs unit tests, examples and `schema-check`, then the acceptance tests on fresh routers (4 shards for one version, 2 each for all channels; the first shard also runs the smoke test) and removes the routers. *(2026-12-23)* `PART=1/2` runs half of the tests, `OFFLINE=0` skips the steps before them |
    | `make check-offline`, `make check-plan` | *(added 2026-12-23)* The steps of `make check` that need no router; which router runs which test |
    | `make check-unit [PART=1/2]`, `make check-static` | *(added 2026-12-25)* The two halves of `make check-offline`: the unit tests of the provider, or a part of them; everything else |
    | `make check-arm64 VERSION=…` | *(added)* The `_arm64` tests and the smoke test on arm64 CHR |
    | `make check-container VERSION=…` | *(added 2026-12-22)* The container test on a router with device-mode `container=yes`; CI runs it on x86 |
    | `make smoke`, `make examples` | *(added)* `terraform apply` of a small configuration; `terraform validate` of every example |
    | `make schema-check` | *(added)* Compares the provider with the RouterOS schemas (ADR-0003) |
    | `make lint`, `make lint-all` | *(added 2026-12-23)* golangci-lint: issues that are new since `origin/main`, or every issue; `make lint` also checks the use of the shared helpers (decision 14) |
    | `make vulncheck` | *(added 2026-12-23)* Known vulnerabilities in the dependencies and in Go (decision 14) |
    | `go run ./tools/ci watch` | *(added 2026-12-21)* CI: decides whether a new RouterOS release needs the acceptance tests on `main`; by hand it only reports |
    | `go run ./tools/ci summary` | *(added 2026-12-21)* CI: the result table of an acceptance run |

    Settings (environment or `make` variables): `CHANNEL`, `VERSION`, `ARCH`,
    `NAME`, `PACKAGES`, `DEVICE_MODE`, `ACCEL`, `BOOT_TIMEOUT`, `SHARDS`,
    `RUN`, `TESTACC_TIMEOUT`, `OUT`, `ROS_STRICT_SCHEMA`, `TOOL_TESTS`
    *(added 2026-12-21)*, `LINT_BASE` *(added 2026-12-23)*. TESTING.md
    describes each. `testenv proxy` is internal (decision 7).
13. *(Added 2026-12-20.)* **Strict schema by default.** `make check`, and so
    CI, sets `ROS_STRICT_SCHEMA=1`: a test fails when the router reports a
    field the resource has no schema entry for, so new RouterOS fields show up
    as soon as a channel ships them (ADR-0003).
14. *(Added 2026-12-23.)* **Static analysis with standard tools.** CI had only
    `go vet` and `actionlint`.
    - **golangci-lint** with its default linters (`errcheck`, `govet`,
      `ineffassign`, `staticcheck`, `unused`), `gofmt` and `nolintlint` (an
      exception names its linter and the reason), in `lint.yml`. It
      reported 251 issues on `main` (212 `errcheck`, 29 `staticcheck`, 5
      `unused`, 3 `gofmt`, 2 `ineffassign`), about two thirds of them in
      `tools/`. Fixing them all at once would touch code that other pull
      requests change, so only issues on lines a pull request
      changes fail it, and the older ones are cleaned up separately. The price
      is that an issue a change causes elsewhere, such as a function that
      loses its last caller, is not reported.
    - **`tools/helpers`**, part of `make lint`: resources and data sources use
      the shared validators, comparisons and attributes of `routeros/` instead
      of writing them again. golangci-lint's `forbidigo` was not enough: it
      forbids names, and these rules need the text of a regular expression,
      the attribute it is on and the other fields of its schema. So it is a
      small program on `go/ast`, without type information, which runs in under
      a second. The 191 places from before are in `known.txt`, which only gets
      shorter; new code can have an exception with a reason. Few false alarms
      matter more than finding every copy: a rule reports only code that the
      helper can replace without another plan, or says how the plan changes.
      There is no rule for a validator written as a function: it may know words
      or ranges that the helper refuses. CI does not run it on `main`, so what
      is already wrong at the merge base is a warning and does not fail the
      next pull request.
    - **govulncheck** in `govulncheck.yml`, on pull requests that change
      `go.mod` or `go.sum` and every Monday on `main`. It runs with the Go of
      `go.mod`, as the release does. Its first run, on 2026-12-23, found
      nothing in the dependencies, but 20 vulnerabilities in the standard
      library of Go 1.27.0, which `go.mod` asked for then: 14 that the provider
      reaches, and 6 that only the tools of this repository reach. With Go
      1.27.5 it finds none.
    - Both are `make` targets that build a pinned version with `go run`, like
      `actionlint`: the Go checksum database verifies it, one version in the
      `Makefile` serves CI, a local run and the hook, and golangci-lint is
      always built with a Go new enough for `go.mod`. The golangci-lint action
      would be faster (no build), but needs a second place for the version.
    - **pre-commit** for contributors who want it, with `gofmt` and `make lint`
      only. lefthook would do the same; the maintainer already has
      pre-commit. The hooks are local
      ones, not golangci-lint's own, which rewrite code (`--fix`) and need the
      version again. Nothing installs it by itself, and CI does not rely on it.

## Options considered

### A. QEMU on the host, x86_64 CHR (chosen)
| Dimension | Assessment |
|---|---|
| Complexity | Low — one small Go program, QEMU from Homebrew/apt |
| Speed | TCG locally (~22 ms/call), KVM in CI |
| Parity with CI | Same image, same tool, same architecture (arm64 tests in CI under TCG) |
| Isolation | Fresh overlay per instance, many instances in parallel |

**Pros:** no third-party image; any RouterOS version the day it is released;
identical in CI. **Cons:** emulation on Apple Silicon; QEMU must be installed.

### B. arm64 CHR with HVF (native speed on Apple Silicon)
Rejected: does not boot (kernel panic, reproducible).

### C. arm64 CHR with TCG
Works, slightly slower than x86_64 under TCG, and differs from CI.
Kept as an option for arm64-specific checks, not the default.

### D. Docker image (`vaerhme/routeros`) under OrbStack / Docker Desktop
Rejected: amd64-only image running a VM inside a container; on Apple Silicon
there is no nested virtualisation, so it is emulation inside emulation.
Third-party, newest tag 7.22, we cannot add 7.25.

*Amended 2026-12-23:* MikroTik now publishes its own image, `mikrotik/chr`
(amd64 and arm64, every channel), so "third-party" and "no 7.25" no longer
hold. Inside it is still QEMU, with a `start.sh` that connects the VM to the
container's network through a bridge and a TAP device. Tried with 7.25.3 on
the M1 Max under OrbStack, one container with 2 CPUs and 1.5 GB, while the Mac
was in use:

| | Result |
|---|---|
| Guest | arm64 under TCG: OrbStack has no `/dev/kvm` on an M1 |
| Privileges | `NET_ADMIN` and `/dev/net/tun`, not the `--privileged` its documentation asks for; none at all with QEMU's user-mode network instead of `start.sh` |
| Address | none by itself with `start.sh`: Docker has no DHCP server, so somebody has to set it on the serial console |
| REST ready | 19 s after a start from a disk that had booted before; the first start was not timed, as it waited for the address |
| REST call (PUT/GET/DELETE avg) | 15.9 ms with user-mode networking (22 to 26 ms in the table above, on another day and load) |
| With the network of `start.sh` | median 11 to 30 ms, but single writes hung for up to 19 s, and an acceptance test did not finish; the cause was not looked for |
| 8 simple acceptance tests | passed in 54 s with user-mode networking |
| Load | 25 to 35 % of a CPU idle, about 85 % during tests, 390 MB |

It is not an option for contributors either. It saves the installation of
QEMU, and nothing else: the speed is that of the same emulation, on a Mac the
guest is arm64 where CI has x86_64, and what `testenv` does (packages,
device-mode, the address, provisioning, the check of MikroTik's sha256) would
have to be done again for containers.

The trial also asked whether interfaces can be added to a running router. Not
to the container: `docker network connect` adds one to the container, and
`start.sh` looks only when it starts. QEMU takes a card at run time only on a
PCIe root port it was started with (`Bus 'pcie.0' does not support
hotplugging` otherwise), and even then arm64 RouterOS 7.25.3 saw it only after
a reboot. x86_64 was not tried. No test needs it: the skipped ones want a switch chip,
a radio, a WPS button, arm64 or a device-mode, and none an Ethernet port more.
If one does, it is another `-device` in `qemuArgs`, there from the start.

### E. Remote Linux host with KVM (e.g. homelab)
Fastest, but needs network access and a machine most contributors do not
have. May be added later as an optional target of the same tool.

## Trade-off analysis

The decisive facts are that HVF cannot boot CHR at all, so every local option
on Apple Silicon is emulated, and that emulation is fast enough (tens of
milliseconds per call, minutes per full run). Given that, the simplest
option that is identical to CI wins: x86_64 CHR, started by a tool we own.
Containers add a layer without adding isolation or speed.

## Consequences

- Easier: testing any PR against any RouterOS version locally; running
  sessions in parallel, one router each; adding 7.25 (and later versions)
  to CI without waiting for someone else's image.
- Harder: the tool has to handle two hypervisor modes and port allocation;
  QEMU is a new prerequisite for contributors.
- Revisit: if MikroTik ships an arm64 CHR without 32-bit binaries, switch the
  local default to arm64 under HVF for native speed. The REST `broken pipe` seen in the baseline run
  was user-mode networking (decision 7, amended); drop the proxy if a later
  libslirp or another QEMU network backend fixes concurrent connections.

## Action items

1. [x] `tools/testenv`: up/down/env/list/versions, KVM/TCG auto-detection,
       x86_64 + arm64, channel → version resolution, sha256-checked image
       cache, qcow2 overlays, port blocks, 4 NICs.
2. [x] REST-based provisioning with port parameter, in `tools/testenv`
       (`.github/scripts/setup_routeros.*` removed with item 6).
3. [x] Harness: keep non-default ports (`provider_test.go`,
       `mikrotik_client_transport_test.go`).
4. [x] Makefile targets and a short "Running acceptance tests" section in the
       README.
5. [x] Full baseline run on 7.25.3 (separate task).
6. [x] CI workflow on the same `make` targets, matrix = the four channels
       (`.github/workflows/module_testing.yml`, see TESTING.md, "CI"), with
       an arm64 job per version.
7. [x] Acceptance tests on `main` after each new RouterOS release and once a
       week (`.github/workflows/routeros-release-watch.yml`, see TESTING.md,
       "New RouterOS releases").
