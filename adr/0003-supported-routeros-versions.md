# ADR-0003: Supported RouterOS versions

**Status:** Accepted
**Date:** 2026-12-20
**Deciders:** forthal

Records the policy the fork has followed since 2.0.0 (commit `21dfa2a`,
pull request #2).

## Context

MikroTik publishes RouterOS 7 in four channels: long-term, stable, testing
and development. In December 2026 they were 7.24.8, 7.25.3 and 7.26rc2
(testing and development were the same release). ADR-0001 builds the CI matrix
from these channels.

Before the fork, the provider claimed to work with RouterOS from 7.8 up:

- 41 test files gated steps with `testCheckMinVersion`/`testCheckMaxVersion`
  for releases from 7.8 to 7.20, and the provider had code paths for old
  releases (a 404 fallback in `routeros_file`, a legacy path for the OVPN
  server, aliases for old cipher names).
- CI tested only 7.12, 7.15 and 7.16, so most of those paths were never run,
  and nothing tested the releases people were installing.
- RouterOS renames and removes parameters between releases. Upstream pull
  requests sometimes removed the old attribute, which breaks configurations
  that still set it; upstream's maintainer asked not to (upstream discussion
  #958).

## Decision

1. **Supported releases** are the current release of each channel. Long-term
   and stable are supported: every test must pass, and a failure blocks a
   change. Testing and development are tested as an early warning: failures
   do not block a change.
2. **Forward compatibility.** A fix for a testing or development release may
   be merged before that release reaches stable, as long as long-term and
   stable still pass.
3. **No workarounds for older releases.** The provider follows the behaviour
   of the current long-term release and newer. Version gates for releases
   older than long-term were removed; gates stay only where supported releases
   differ from each other (for example SSH keys, which 7.25 handles
   differently from 7.24).
4. **Renamed and removed parameters.** While a supported release still takes
   the old name, the provider keeps the old attribute working: it is
   translated in `routeros/mikrotik_compatibility.go` or
   `routeros/mikrotik_resource_drift.yaml` and marked deprecated. An attribute
   that no supported release takes never worked on them, so it is renamed or
   removed; that is a breaking change and goes into a major release.
5. **When long-term moves on,** translations for names that no supported
   release takes any more may be dropped, again only in a major release.
6. **Terraform.** The provider uses plugin protocol 5
   (terraform-plugin-sdk/v2), so every Terraform since 0.12 and OpenTofu can
   load it. Tests run on the newest Terraform 1.x only.

## Options considered

### A. A fixed oldest version (for example 7.12, as upstream CI did)

| Dimension | Assessment |
|---|---|
| Test effort | High: every supported release needs a router in CI |
| Code | Version gates and fallbacks in many resources |
| Value | Low: old releases have known security fixes missing |

Rejected: the combinations grow with every release, and the old paths were
untested anyway.

### B. The last N stable minor releases

Rejected: "N" is arbitrary, and it still needs version gates. MikroTik's own
channels already say which releases it maintains.

### C. The current release of each channel (chosen)

| Dimension | Assessment |
|---|---|
| Test effort | One router per channel release (three in December 2026), on two architectures in CI (ADR-0001) |
| Code | One code path; translations only for supported renames |
| Value | Matches what MikroTik maintains and what users install |

## Consequences

- Users on releases older than long-term are not supported. The provider may
  still work for them, but nothing tests it, and they should pin a version of
  the provider that did.
- The code lost its gates and fallbacks for 7.8–7.20 and is simpler.
- Each time a channel moves to a new release, CI tests the new release on the
  next run; new fields or changed behaviour show up there first, usually on
  testing and development.
- Deprecations accumulate until long-term moves on; then a major release can
  drop them.

## Action items

1. [x] Remove the version gates and fallbacks for releases older than
   long-term (`21dfa2a`).
2. [x] Rename or remove attributes no supported release takes (pull request
   #2, breaking, 2.0.0).
3. [x] Document the policy in `README.md`, `TESTING.md` and `AGENTS.md`.
4. [ ] When long-term moves to 7.25, review the deprecated attributes for the
   next major release.
