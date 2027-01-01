# Working on this repository

Rules for anyone changing this repository, people and coding agents alike.
How to run the tests is in [TESTING.md](TESTING.md); decisions are in
[adr/](adr/README.md).

## The fork

- This repository is a fork of
  `terraform-routeros/terraform-provider-routeros`, published as
  `forthal/routeros`. `origin` is the fork, `upstream` the original.
- Open pull requests, issues and comments on the fork only
  (`gh ... -R forthal/terraform-provider-routeros`). Nothing is posted
  upstream unless the maintainer of the fork asks for it.
- Before fixing something, look for an upstream pull request or issue about
  it. Taking its code: add `Co-authored-by: Name <email>` of its author to
  the commit. Fixing it independently: name the upstream pull request in the
  pull request description, so the changelog can credit it.

## Commits and branches

- Conventional commits: `type(scope): summary`, for example
  `fix(ovpn_server): ...`. semantic-release picks the next version from them:
  `fix` a patch, `feat` a minor release, and `!` after the type or a
  `BREAKING CHANGE:` footer a major one (`.releaserc`; ADR-0003, amended
  2027-01-01), with the footer under "BREAKING CHANGES" in the release notes.
  One such commit on `main` makes the next release a major one, so breaking
  changes are collected and released together: the maintainer approves no
  release before the last of them is on `main`. `chore(release)` is reserved
  for the release commit.
- A change existing configurations need a change for (a String that becomes
  a list, an attribute that becomes required), or that makes an unchanged
  configuration do something else, has that footer, and the footer says what
  users have to change in their configuration. Examples in
  it are fenced code (```` ```terraform ````): text that is only indented is
  not shown as code in the release notes.
- Branches: `type/short-description` (`feat/`, `fix/`, `docs/`, `chore/`,
  `ci/`, `test/`).
- Commit with the GitHub noreply address; pushes that expose a private email
  are rejected. Sign commits where you can; it is not enforced, and the
  release commits of the release job are unsigned.
- Commits, branch names and pull requests do not mention AI assistants and
  carry no co-author trailer or "Generated with" line for them;
  CONTRIBUTING.md says once that AI assistants are used (ADR-0002).
- Never rebase or force-push a branch that is already pushed; to catch up
  with its base branch, merge the base branch into it.
- Every push to `main` (release) and `devel` (prerelease) starts the release
  workflow, which waits for approval in the `release` environment. Merge to
  `main` only what is meant to be released.
- Pull requests are merged with a merge commit only (the repository allows
  no squash or rebase merge): GitHub cannot sign the commits a rebase
  creates, so they lose their Verified signature.
- Branch from `main` and open the pull request to `main`; each merge is
  released.
- `devel` is only for a change that should ship as a prerelease first: a
  large or risky change, or a breaking one users should try. Merge `main`
  into `devel` first, open the pull request to `devel`, and when it is ready
  bring `devel` to `main` with a release pull request.
- A large task (several menus, worked on in parallel) has a task branch from
  `main`, and each part a branch from the task branch, named like
  it with the part at the end: `feat/routing-menus` and
  `feat/routing-menus-bgp` (Git allows no `feat/routing-menus/bgp` next to it).
  - A part is tested in CI with the tests it needs (`make ci-test`, TESTING.md,
    "Selected tests in CI") and reviewed on its own. Then it goes into the task
    branch as one signed commit for each menu, made locally with
    `git merge --squash` and written after the review, with the
    `BREAKING CHANGE:` footer where it needs one: the release notes come from
    these commits.
  - The task branch has the pull request to `main`, with the full acceptance
    tests, a review of the whole and a merge commit like any other. It lives a
    day or two, and there is one for each package of work.
  - A small change has one branch and one pull request, as above.
- `main` and `devel` cannot be deleted or force-pushed, by admins either.

## Changing the provider

- RouterOS: the current release of each MikroTik channel is tested
  (long-term, stable, testing, development). Long-term and stable are
  supported, and the maintainer does not merge while they fail (GitHub does
  not enforce it); testing and development only warn. See TESTING.md and
  ADR-0003.
- Prefer keeping an attribute working over removing it: a parameter that
  RouterOS renamed or removed, while a supported release still takes the old
  name, is translated in `routeros/mikrotik_compatibility.go` or
  `routeros/mikrotik_resource_drift.yaml`. An attribute that no supported
  release takes (a misspelling, or a name RouterOS changed before the oldest
  supported release) never worked, so it is not translated: rename or remove
  it, and Terraform then rejects it at plan instead of the router at apply.
  Removing or renaming a provider attribute (ADR-0003 decisions 5 and 6,
  amended 2026-12-22 and 2027-01-01):
  - Remove only an attribute that was `Deprecated` (the SDK's
    `Deprecated:` field) in at least one earlier release: deprecate it
    first, remove it in a later major release, with a `BREAKING CHANGE:`
    footer that says what to delete from configurations.
  - Rename by adding the new name and keeping the old one as a `Deprecated`
    alias: the same RouterOS field, `ConflictsWith` the new name, both
    `Optional` and `Computed` (moving to the new name then plans nothing).
    The alias is removed later as above.
  - A type change of group (c) is a `feat` with the footer (ADR-0003
    decision 7), and a `SchemaVersion` bump and a `StateUpgrader` where the
    type in the state changes. A set becoming a list needs none: the state
    of either is a JSON array. Say so next to the attribute, with a test
    that the old state decodes.
  - A list of strings uses `ListElem` and the other helpers of
    `routeros/provider_list_attributes.go`. One that was a string `"a,b"` in
    a release also goes into `upgradeStringsToLists` around the resource, and
    into the tables `upgradedStrings` (state upgrade) and `listAttributes`
    (acceptance) of the tests.
  - A yes/no argument is a `TypeBool`. One that was a string in a release
    also goes into `upgradeStringsToBools` around the resource
    (`routeros/provider_bool_attributes.go`), and into the table
    `upgradedBools` of the tests. The matchers where not set differs from no
    (`fragment`, `arp_gratuitous`) are strings from before the provider planned
    the removal of a `false`, and stay so (ADR-0005).
  - An attribute becomes `Required` only if it takes every value an item on a
    router can have, also an empty one, so that an imported item can be
    managed (`routeros/provider_required_attributes.go`).
  - A list that RouterOS negates as a whole (`!a,b`) also goes into
    `MetaNegatedFields`, with `NegatableListElem` and `NegatableLists`
    (`routeros/provider_list_negation.go`): in a configuration every value
    has the `!`, or none.
- A field RouterOS reports gets a schema entry with the type and access
  RouterOS has (settable fields `Optional`, status values `Computed`). Skip it
  with `PropSkipFields` only for counters and transient values.
- An attribute that long-term does not have yet goes into
  `minVersionAttributes` (`routeros/mikrotik_min_version.go`) with the first
  release that has it: a new value on an older release fails at plan, and
  left out it is not sent. Name the release in its description
  (`RouterOS 7.26+.`). `go test ./tools/schema_changes` compares the table
  with the syntax dumps.
- Every new or changed resource, attribute or behaviour gets an acceptance
  test that sets it (or, for a read-only field, checks that it is read), and
  every bug fix a test step that fails without the fix. Use the test router:
  `PACKAGES` and `DEVICE_MODE` of `make testenv-up` cover packages and
  device-mode features. What CHR cannot have (switch chip, LEDs, radios) is
  tested on a real router and skips elsewhere. Only what no test router has
  goes untested; the pull request names it and says why.
- A resource is tested with `testLifecycle`: its data in
  `resource_<name>_lifecycle_test.go`, and only what is different in its menu,
  with a reason, in `resource_<name>_test.go` (TESTING.md, "Tests of a whole
  resource").
- A file that starts with "Code generated by tools/schema_changes" is not
  edited: change the own part in `tools/schema_changes/resources/` and run
  `make generate`. Rules for clearing and minimum versions of such a resource
  come from there, too (`tools/schema_changes/README.md`, "Generated
  resources"). `make own-part RESOURCE=...` writes the own part of a resource
  that is still by hand.
- `make schema-check` compares the provider with the RouterOS schemas of
  every channel and of real devices, names and types: an attribute gets the
  type RouterOS gives the argument (bool for yes/no, a number in RouterOS's
  range, a string with `TimeEqual` for a time, the keywords in
  `StringInSlice`, a list where RouterOS takes several values).
  `tools/schema_changes/known.txt` and `known_types.txt` list accepted
  exceptions with a reason; fix the provider rather than adding to them. A
  new resource or attribute passes it before merging, with a probe run on a
  test CHR where it reports `not-probed` (ADR-0005). Where it reports
  `abbreviation`, run `go run ./tools/schema_changes -keywords`: the provider
  takes only full words.
- `docs/` is generated: change the schema descriptions, `templates/` or
  `examples/`, then run `make docs`. CI fails when that changes a file.
- Prefer a standard, maintained library to custom code, in the provider and
  in `tools/` alike (for example `go-github` for the GitHub API,
  `go-githubactions` for Actions outputs, `go-retryablehttp` for retries).
  Write custom code only for what is specific to this project (ADR-0001,
  decision 1).

### Helpers

Use the shared validators, comparisons and attributes of `routeros/` instead
of writing them again. `make lint` checks it (`tools/helpers`) and names the
helper to use.

| You need | Use |
|---|---|
| A time | `ValidationTime`, `ValidationTimeOr(words...)`, `ValidationDurationBetween`, `ValidationDurationAtLeast`; compare with `TimeEqual`, or `TimeValueEqual` where an attribute left out goes back to its `Default` |
| A MAC address | `PropMacAddressRw(description, required)`, or `validateMac` (`ValidationMacAddress` for a matcher that takes `!`) with `MacAddressEqual` |
| A number in a string attribute | `ValidationNumber(min, max, words...)`, `ValidationWholeNumber` without units; compare with `HexEqual` |
| 0 to 65535 | `Validation64k` |
| A VLAN ID | `PropVlanIdRw(description, required)` |
| The length of a secret | `ValidationSecretLen`: its message does not show the value |
| To compare rates (`30M` is 30000000) and sizes (`64M` is 67108864) | `BitsEqual`, `BytesEqual` |
| Left out, the router keeps its value | `AlwaysPresentNotUserProvided`; with a comparison `NotUserProvidedOr(compare)`; `leftOutOrUnset(word)` where RouterOS does not show the word |
| The elements of a list of strings | `ListElem(words...)`, `ListElemFunc(validate)`, `TextListElem()`, `SecretListElem()` |
| `comment`, `disabled`, `enabled`, `name` | `PropCommentRw`, `PropDisabledRw`, `PropEnabled(description)`, `PropName(description)`; `PropEnabledRemovable(description)` where a server must go off with its line in the configuration |
| `dynamic`, `invalid`, `running`, `inactive` | `PropDynamicRo`, `PropInvalidRo`, `PropRunningRo`, `PropInactiveRo` |

`validation.StringInSlice` is the right validator for a list of words. Where a
helper does not fit, say why on the line above:
`//helpers:allow <rule> <reason>`. `tools/helpers/known.txt` lists the places
from before their rule. It only gets shorter: after replacing one, run
`go run ./tools/helpers -update`. TESTING.md, "Static analysis", says how to
add a rule.

## Before a pull request

- `make check` (or at least `make testacc` for the resources you changed,
  `make smoke` and `make examples`) on a test router from `make testenv-up`.
- `go test ./routeros` must pass without a router.
- `make lint` must pass: CI fails on golangci-lint issues on lines the pull
  request adds or changes, on changed Go files that are not formatted, and on
  code that writes a shared helper again ("Helpers" above).
  Fix the issue; a `//nolint:<linter> // <reason>` needs both parts. Leave older
  issues to their own pull request. `pre-commit install` is optional
  (TESTING.md, "Static analysis").
- `make vulncheck` after a change of `go.mod`.
- `make ci-test RUN=...` runs the tests you name in CI, on several RouterOS
  versions, without a router of your own (TESTING.md, "Selected tests in CI").
  It is for the work on a change; the full run on the pull request stays
  required.
- State in the pull request what you ran and on which RouterOS versions.
- Review the whole pull request for bugs before asking for the merge, and
  again after a larger change to it. Fix what the review finds, or say in the
  pull request why a finding stays. A coding agent runs a code review itself;
  its findings are not posted as pull request comments unless asked.
- The review compares the task, the code, the generated docs, the ADRs and the
  tests with each other: what a user meets (a default, a limit, an exception,
  a changed plan) is in the docs as the code behaves, and a statement the
  change makes untrue is corrected in the same pull request.
- Keep the pull request description up to date with what the branch
  changes, breaking changes first.

## Safety

- Test routers listen on 127.0.0.1 only; never expose them to a network.
- Only the release job sees the signing key. Do not add workflows that run
  on `pull_request_target` or give secrets to code from pull requests.
- Pin third-party actions in `release.yml` to a commit.

## Decisions

A decision that changes how the project works (supported versions, testing,
releases) gets an ADR in `adr/`, numbered in order and listed in
`adr/README.md`.
