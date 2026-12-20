# Architecture Decision Records

Decisions about how this fork is tested, maintained and released.
Each record is immutable once **Accepted**; a later decision supersedes it with a new record.

| ADR | Title | Status |
|-----|-------|--------|
| [0001](0001-test-environment.md) | Test environment: RouterOS CHR in QEMU, locally and in CI; versions from release channels | Accepted |
| [0002](0002-upstream-pull-requests.md) | Reviewing and integrating upstream pull requests | Accepted |
| [0003](0003-supported-routeros-versions.md) | Supported RouterOS versions: the current release of each channel | Accepted |
| [0004](0004-release-and-distribution.md) | Releasing and distributing the fork | Accepted |

## Process

1. Copy the structure of an existing ADR, take the next number, status **Proposed**.
2. Discuss and change it in a pull request; record measurements, not impressions.
3. Merge as **Accepted**. Later changes need a new ADR that marks this one **Superseded**.
