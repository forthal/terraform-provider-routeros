# Security policy

## Supported versions

Only the latest release gets security fixes, as a new release. Older releases
get none: there are no branches for them. The newest version is on the
[releases page](https://github.com/forthal/terraform-provider-routeros/releases/latest);
read "BREAKING CHANGES" in the release notes before you update.

Which RouterOS releases the provider supports is in
[TESTING.md](TESTING.md#supported-versions).

## Reporting a vulnerability

Please do not open a public issue, discussion or pull request for it. Use
GitHub's private reporting:

1. Open [Report a vulnerability](https://github.com/forthal/terraform-provider-routeros/security/advisories/new)
   (tab "Security" of the repository). You need a GitHub account.
2. Describe what an attacker can do, and how to repeat it: the version of the
   provider and of RouterOS, the transport (`https`, `http`, `apis` or `api`)
   and the smallest configuration that shows it.
3. Replace passwords, keys and public addresses with made-up values. Do not
   attach a state file, an export or a backup of a router.

Only you and the maintainer see the report. The fix and, where it is needed, a
security advisory are published together with the new release.

## What belongs here

- Yes: a secret that the provider shows in a plan or an error or writes to the
  log unmasked, a connection to a router with the wrong certificate, a release
  file that does not match its signature.
- No: a vulnerability in RouterOS itself. Report it to
  [MikroTik](https://mikrotik.com/supportsec).
- Known, and not a vulnerability: Terraform keeps the values of a configuration
  in the state, secrets included. See
  [Secrets](docs/index.md#secrets) for what is hidden where.
