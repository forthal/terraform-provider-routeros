# ADR-0002: Reviewing and integrating upstream pull requests

**Status:** Accepted
**Date:** 2026-12-20
**Deciders:** forthal

Records the process the fork has followed since the work on 2.0.0 (pull
requests #4 and #6).

## Context

Upstream (`terraform-routeros/terraform-provider-routeros`) merged its last
pull request on 2026-03-16 and released v1.99.1 on 2026-03-08. On 2026-12-20
it had 47 open pull requests and 64 open issues, and new pull requests keep
arriving.

- Many of the open pull requests fix or extend resources for RouterOS
  7.20–7.26. 32 of them touch the same files as the fork's RouterOS 7.25
  fixes or as each other (BGP, container, bridge, DHCP server, users and SSH
  keys), so they cannot be merged one by one without conflicts.
- Upstream CI tested RouterOS 7.12, 7.15 and 7.16 on a third-party image. A
  green check on an upstream pull request says nothing about the RouterOS
  versions the fork supports (ADR-0003).
- Quality varies: some pull requests only hide new fields with `SkipFields`,
  mark everything `Computed`, or remove attributes that users still set. The
  upstream maintainer proposed keeping removed attributes in the schema as
  deprecated (upstream discussion #958).
- Other forks carry fixes of their own (for example
  `the-maldridge/terraform-provider-routeros`).
- The authors of that work deserve credit, whether the fork takes their code
  or solves the same problem independently.

## Decision

1. **The fork does not wait for upstream.** It integrates the work itself and
   posts nothing upstream (pull requests, issues, comments) unless its
   maintainer asks for it.
2. **Triage first.** Every open upstream pull request and issue gets a verdict
   with a reason: already done in the fork, take, check on a test router, or
   not worth it. The triage is kept outside the repository and redone when
   enough new upstream work piles up.
3. **Group by the files they touch.** Pull requests and issues to take are
   grouped so that one group touches one area; each group is one branch and
   one pull request to the fork's `main` (ADR-0004). Groups that touch the same
   files go one after the other.
4. **Same bar as any change.** Upstream code is adapted to the rules in
   `AGENTS.md`: an acceptance test that sets every new or changed attribute, a
   failing-then-passing test step for every bug fix, `make check` green on
   long-term and stable, `make schema-check`, and a code review of the whole
   pull request. Attributes that a supported RouterOS release still takes keep
   working, and type changes follow its rules (ADR-0003).
5. **Credit.** Code taken from an upstream pull request keeps its author as
   `Co-authored-by: Name <email>`, with the address from the author's own
   commits. A problem solved independently names the upstream pull request and
   its author in the pull request description, so the changelog can credit
   them. Other forks are treated the same way.
6. **What CHR cannot test** (switch chip, radios, LEDs) is taken only if it
   cannot break the rest of the resource; the pull request names what stays
   untested and why.
7. **AI assistants.** The fork is developed with AI coding assistants, and
   the README says so once. Commits, branches and pull requests do not
   mention them and carry no trailer or footer for them; every change passes
   the same tests and review whoever wrote it.
   *Amended 2026-12-27: `CONTRIBUTING.md` says so instead of the README,
   which starts with what the provider does.*

## Options considered

### A. Merge each upstream pull request as it is, one by one

| Dimension | Assessment |
|---|---|
| Effort | Low per pull request, high overall: conflicts in 32 of them |
| Quality | Inherits untested code and attribute removals |
| Credit | Automatic (original commits) |

Rejected: the pull requests conflict with each other and were never tested
on the supported RouterOS versions.

### B. Triage, group, re-test and credit (chosen)

| Dimension | Assessment |
|---|---|
| Effort | Medium: one review and test run per group |
| Quality | Same bar as the fork's own changes |
| Credit | `Co-authored-by` or a named mention |

Cherry-picking upstream commits to keep their authorship was considered as
the way to credit authors; it was dropped because the code is nearly always
changed while it is adapted, and `Co-authored-by` credits the author without
pretending the original commit is what ships.

### C. Contribute to upstream and wait for it to merge

Rejected: upstream has merged nothing for nine months; users of RouterOS 7.25
need the fixes now.

## Trade-off analysis

B costs a review and a test run per group instead of a click per pull request,
but it is the only option that delivers the fixes now and tested on the
releases users run. Grouping by files turns 32 conflicting pull requests into
a handful of sequential branches. Re-implementing instead of merging loses the
original commits, so credit has to be added by hand; `Co-authored-by` keeps it
in the history and GitHub shows the authors on the commits.

## Consequences

- The fork carries most upstream fixes, tested on current RouterOS, without
  depending on upstream activity.
- Integrating costs more per change than a merge: each group is reviewed and
  tested again.
- Commit history differs from upstream; upstream changes are ported, never
  merged, so the fork stays independent of upstream's branch history.
- If upstream becomes active again, the fork's maintainer can offer the
  changes back; nothing here prevents it.

## Action items

1. [x] Compare the fork with the eight overlapping upstream pull requests and
   take what is missing (pull request #4).
2. [x] Take the fixes of the `the-maldridge` fork (pull request #6).
3. [x] Triage all open upstream pull requests and issues (2026-12-20: 43 done,
   37 to take, 12 to check, 19 not worth it), grouped into nine branches.
4. [ ] Work through the groups, one pull request each.
