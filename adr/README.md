# Architecture Decision Records

Decisions about how this fork is tested, maintained and released.
Once **Accepted**, a record changes only by dated amendments that keep its decision and bring the details up to date ("*Amended YYYY-MM-DD:* …"); a decision that is reversed or replaced gets a new record that marks the old one **Superseded**.

| ADR | Title | Status |
|-----|-------|--------|
| [0001](0001-test-environment.md) | Test environment: RouterOS CHR in QEMU, locally and in CI; versions from release channels | Accepted |
| [0002](0002-upstream-pull-requests.md) | Reviewing and integrating upstream pull requests | Accepted |
| [0003](0003-supported-routeros-versions.md) | Supported RouterOS versions: the current release of each channel | Accepted |
| [0004](0004-release-and-distribution.md) | Releasing and distributing the fork | Accepted |
| [0005](0005-attribute-types.md) | Attribute types follow RouterOS, checked on every change | Proposed |
| [0006](0006-safe-mode.md) | Safe Mode around writes, as an option | Accepted |
| [0007](0007-generated-resources.md) | Resources are generated from the dumps and an own part | Accepted |

## Process

1. Copy the structure of an existing ADR, take the next number, status **Proposed**.
2. Discuss and change it in a pull request; record measurements, not impressions.
3. Merge as **Accepted**.
4. Later: a change that keeps the decision is a dated amendment in the same record, made in a pull request; a reversed or replaced decision needs a new ADR that marks this one **Superseded**.
