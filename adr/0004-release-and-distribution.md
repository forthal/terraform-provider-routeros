# ADR-0004: Releasing and distributing the fork

**Status:** Accepted
**Date:** 2026-12-20
**Deciders:** forthal
**Amended:** 2026-12-24 — task branches for large tasks (decision 3).
**Amended:** 2027-01-01 — a breaking change makes a major release (decision 2).

Records how 2.0.0 was released (pull request #3, merged through #2, and the
release pull request #7) and the branch flow adopted afterwards (#8, #9).

## Context

The fork has to be released so that anyone can use it from the Terraform
Registry. Upstream's release setup did not fit:

- The provider is published as `terraform-routeros/routeros`, a namespace the
  fork does not own.
- The release workflow pushed with a personal access token
  (`ROUTEROS_ACTIONS`), had no environment and used actions pinned to tags.
- semantic-release ran on every push to `main` and `devel`, and `devel` was
  a stale branch from 2023.
- `package.json` named the upstream repository, so semantic-release would
  have targeted upstream.
- Upstream issue #1043 asks MikroTik to take over the provider; nothing
  suggests upstream will release again soon.

## Decision

1. **Registry address `forthal/routeros`.** Resource and data source names
   stay as upstream's, so configurations change only `source`. The new address
   is one of the breaking changes of 2.0.0; users move
   their state with `terraform state replace-provider` (README and the
   migration guide). The Go module path stays
   `github.com/terraform-routeros/terraform-provider-routeros`: it is not a
   public Go API, and keeping it keeps ports from upstream cheap.
2. **Versions from commits.** semantic-release picks the version from
   conventional commits and writes `CHANGELOG.md`; `main` makes releases,
   `devel` makes prereleases (`x.y.z-devel.N`). A commit with the scope
   `no-release` does not make a release.
   *Amended 2027-01-01:* a breaking commit makes a major release. In the 2.x
   line `.releaserc` kept it a minor one (ADR-0003, decisions 5 to 7).
3. **Branches.** Pull requests go to `main`. Every merge starts a release
   run; merges with releasable commits (`feat`, `fix`, `perf` or breaking)
   publish a release once approved.
   `devel` is only for a large, risky or breaking change that should ship as a
   prerelease first; `main` is merged into `devel` before use, and `devel`
   comes back through a release pull request. Pull requests are merged with a
   merge commit only, so the history keeps each commit as it was pushed and
   reviewed (and its signature, where it has one: signing is best-effort and
   not enforced, since the release job's commits are unsigned). A branch that
   is already pushed is never rebased or force-pushed; it catches up by
   merging its base branch. A ruleset forbids deleting or force-pushing `main` and `devel`, with no
   bypass, so merging a release pull request cannot delete `devel` (it did
   once, after pull request #7). Tags `v*` cannot be changed or deleted except
   by an admin. The ruleset does not require pull requests or status checks:
   either would also stop the release job from pushing the release commit,
   and a personal repository cannot let GitHub Actions bypass a ruleset. That
   long-term and stable must pass before a merge is the maintainer's rule.
   *Amended 2026-12-24:* a large task, such as a package of new menus, has a
   task branch from `main`, so that its parts can be worked on in parallel,
   each on a branch from the task branch. Such a branch is tested with
   selected tests in CI (`selected_testing.yml`, ADR-0001, decision 10) and
   reviewed, then goes into the task branch as one signed commit for each menu.
   The squash is made locally with `git merge --squash`, since the repository
   allows no squash merge, and only after the review, when the summary and the
   `BREAKING CHANGE:` footer are known: semantic-release writes the release
   notes from these commits, and the attempts before them would fill the notes
   with changes that no release had. The rule against rewriting pushed branches
   holds: the squash adds a commit to the task branch and leaves the other
   branch as it is. The task branch has a normal pull request to `main`: all
   acceptance tests, a review of the whole, a merge commit, one release. It
   lives a day or two, one for each package, so that it stays close to `main`.
   Small changes keep the flow above, and `devel` stays for risky changes that
   should ship as a prerelease first.
4. **Signing.** GoReleaser v2 builds a zip per platform and `SHA256SUMS`,
   signed with a GPG key used only for releases (`63AD5F00F0027A07`, not the
   maintainer's personal key). Its public key is registered in the Terraform
   Registry.
5. **The release job is the only place with secrets.** The key and its
   passphrase are secrets of the `release` environment, which needs the
   maintainer's approval for every run. The job pushes the release commit and
   tag with its own `GITHUB_TOKEN` (`contents: write`; the workflow default is
   no permissions), so no personal token exists. In `release.yml`,
   third-party actions are pinned to a commit and checkout does not keep
   credentials; no workflow
   runs on `pull_request_target`. Workflows from outside contributors' pull
   requests wait for approval; secret scanning and push protection are on.
6. **GoReleaser is checked before a release.** Pull requests that change
   `.goreleaser.yml` or the release workflow run `goreleaser check`
   (`goreleaser_check.yml`), which fails on errors and deprecations.

## Options considered

### Registry address

| Option | Assessment |
|---|---|
| Keep `terraform-routeros/routeros` | Impossible: the namespace belongs to upstream |
| `forthal/routeros` (chosen) | One-line `source` change and a state command for users |
| No Registry release | Users would have to build the provider themselves |

### Push credentials

| Option | Assessment |
|---|---|
| Personal access token (upstream) | Long-lived, wide scope, tied to a person |
| Job `GITHUB_TOKEN` (chosen) | Expires with the job, scoped to this repository; its pushes do not start other workflows, which the release does not need |

### Signing key

| Option | Assessment |
|---|---|
| Maintainer's personal key | A leak exposes the maintainer's identity everywhere |
| Dedicated release key (chosen) | Can be revoked and replaced without touching anything else |

### Branch flow

| Option | Assessment |
|---|---|
| All work through `devel`, release pull requests to `main` | Every change waits for a release pull request; `devel` must be synced after each release |
| Pull requests to `main`, `devel` for prereleases only (chosen) | Fixes ship on merge; risky changes still get a prerelease |

2.0.0 itself went out through `devel` and a release pull request (#7); the
flow above replaced it right after.

## Trade-off analysis

A new Registry address costs every user one `source` change and one state
command, but it is the only way to publish at all. The job token and a
dedicated key keep the blast radius of a leak small, at the cost of one manual
approval per release. Releasing from `main` on merge makes fixes reach users
quickly; the price is that `main` must always be releasable, which the
acceptance tests on every pull request (checked by the maintainer before the
merge) and the approval step guard.

## Consequences

- Users switch with one `source` change and one state command; 2.0.0 and
  every later release are in the Registry. The documentation pins
  `version = "~> 3.0"` (`~> 2.0` before 3.0.0); prereleases install only when
  pinned exactly.
- Every merge to `main` starts a release run, and one with releasable
  commits publishes a release once the maintainer approves it, so `main` must
  always be releasable; breaking changes should go through `devel` first.
- A leaked token of another workflow, or a contributor's token, cannot
  release: the signing key is only in the `release` environment, behind the
  maintainer's approval. The maintainer's own credentials can release.
- The Terraform Registry does not publish a new provider whose only GitHub
  release is a prerelease ("release is a draft or pre-release"); the first
  publish needs a release that is not marked as one.

## Action items

1. [x] Rewrite `release.yml` with `GITHUB_TOKEN`, the `release` environment
   and pinned actions (`c26ff2f`).
2. [x] Publish as `forthal/routeros` (`880568a`, breaking) and document the
   switch from upstream.
3. [x] Release 2.0.0.
4. [x] Replace the deprecated `archives.format` in `.goreleaser.yml` and
   check the configuration on pull requests (pull request #10).
5. [ ] Limit the `release` environment to the `main` and `devel` branches, so
   a workflow started on another branch cannot reach its secrets even with
   approval.
