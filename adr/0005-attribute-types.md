# ADR-0005: Attribute types follow RouterOS, checked on every change

**Status:** Proposed
**Date:** 2026-12-21
**Deciders:** forthal

Refines decision 9 of ADR-0003 ("the type and access RouterOS gives it") for
types, with the tool and the check of pull request #23 (task T-012).

## Context

A Terraform attribute whose type differs from what RouterOS takes fails in
ways users notice late:

- A string where RouterOS takes a list holds one value. A second value is
  written as `a,b`, read back in another order or form, and every plan shows
  a change. Making the attribute a list breaks configurations (ADR-0003,
  decision 7), so the mistake is costly to undo.
- A number or a bool where RouterOS also takes words (`unlimited`, `auto`)
  cannot express them. A string without `TimeEqual` where RouterOS takes a
  time shows `1m` and `60s` as a change.
- A validation the provider adds may refuse values RouterOS takes.

Nothing checked types before. The first full check (pull request #23,
RouterOS 7.24.8, 7.25.3 x86 and arm64, 7.26rc2) found 775 lines worth
recording: 95 lists the provider takes as one value, 46 yes/no arguments
that are not bools, 74 times compared as text, 113 validations that reject
values RouterOS takes, and 327 attributes nobody could yet tell to be a
list or one value.

Order was measured on CHR 7.24.8 and 7.26rc2, with the same result on both
(`b,a` and `a,a` written to every argument the probe found to be a list,
then read back). RouterOS keeps the order of most lists; it sorts about 37
and drops their duplicates. No `TypeList` attribute is sorted by RouterOS,
but 52 `TypeSet` attributes keep their order in RouterOS, and for some of
them the order means something (`dns_server` and `wins_server` of a PPP
profile, `enc_algorithms` of an IPsec proposal).

Where the types can come from:

- **The syntax** (`/console/inspect request=syntax,completion`) names
  numbers and their range, times, keywords and yes/no. It says that an
  argument is a list only for some (`X[,X*]`, `(max N times)`). For an
  address, a prefix, the name of another item or a compound value
  (`Address[/Prefix]`, `Start[-End]`) it describes one value and does not
  say whether several are taken.
- **The router** answers that: a value written to an item and read back,
  and RouterOS scripting's `:typeof` of what it stored (`array` for a
  list). Only a router can do this, so it runs on a test CHR.
- **The MikroTik manual** gives types in prose for some arguments, is often
  behind RouterOS, and covers menus CHR does not have (switch chip, PoE,
  RouterBOARD buttons). Its developer guide (checked 2026-12-21) documents
  the API, REST and scripting data types, but not the type of any
  command's argument.

## Decision

1. **The type of an attribute is the one RouterOS takes:** a bool for an
   argument that takes only yes and no; a number for one that takes only
   whole numbers, validated against RouterOS's range; a string with
   `TimeEqual` for a time; `StringInSlice` for an argument that takes only
   keywords; a list or a set where RouterOS takes several values. A string
   stays a string where RouterOS takes text, words next to numbers, or a
   compound value.

   Of several values, a `TypeList` where RouterOS keeps the order given and
   the order means something (DNS servers in order of use, encryption
   algorithms in order of preference); a `TypeSet` where RouterOS sorts the
   values or drops duplicates, or where the order means nothing (interfaces,
   prefixes). A list whose order means something is never a set: Terraform
   would send it in its own order.
2. **Sources, in this order:**
   1. the syntax dump of a test CHR for every tested release
      (`tools/schema_changes/syntax/<version>.json`, `make schema-dump`);
   2. the list probe on a test CHR, for what the syntax cannot tell
      (`tools/schema_changes/lists/<version>.txt`, `make schema-probe`):
      addresses, prefixes, names of items, symbols in the singular, and
      compound values, which may be lists too. From RouterOS 7.26, `print`
      with `.json` shows a list as an array even with one value or none,
      without writing anything; on 7.26rc2 it agreed with the probe on all
      169 arguments both had a verdict for. 7.24 and 7.25 do not have it, so
      the probe still decides there;
   3. the MikroTik manual, only for menus CHR does not have, or to settle a
      disputed case (`tools/schema_changes/docs_types.txt`). Each line links
      to its page, and a fix based only on the manual says so in its pull
      request.

   The router wins any conflict. A default the manual gives that differs
   from the provider's is listed (`-types -markdown`) but not changed
   (ADR-0003, decision 8). MikroTik's descriptions are not copied.
3. **The check is permanent.** `make schema-check` and the `Attribute types`
   step of the tool tests (on every change to `routeros/**` or `tools/**`)
   fail on a type problem and on an attribute only the probe can decide
   that has no verdict (`not-probed`), unless
   `tools/schema_changes/known_types.txt` lists it. Each line there gives a
   reason: the ADR-0003 group of its fix, `(a)`, `(b)` or `(c)`, or `ok:`
   (looked at, not a problem), or `todo:` (why the probe has no verdict
   yet). For `rejects` and `enum` the line also lists the values, so a new
   value fails the check again. A line that no longer matches a problem
   fails the check too.
4. **New resources and attributes** (also from upstream pull requests,
   ADR-0002) pass the check before they are merged. Where the check reports
   `not-probed`, the menu is probed on a test CHR (`make schema-probe` with
   `-f <path>`). A `todo:` line is acceptable only when the probe cannot
   reach a verdict, and the line says why.
5. **Lists are tested through the provider.** An attribute that RouterOS
   takes as a list has an acceptance test that applies at least two values,
   applies them again in another order, and expects an empty plan after
   each apply, over the API and over REST. For a `TypeList` the test also
   reads the order back from the router.
6. **New releases.** When a channel moves to a new release, its syntax dump
   and probe file are made on a test CHR of that release. Until then
   `make schema-check` warns that the release's types are not checked.
7. **Fixes follow ADR-0003, decision 7:** (a) widening, a minor release with
   a state upgrader; (b) a fix that keeps the type in the state, a patch
   release; (c) breaking, which waits for the owner's decision and a major
   release.

## Options considered

### A. The manual as the source

No work on routers. Rejected: the manual gives no type for most arguments,
not even in the developer guide, and is behind RouterOS.

### B. The syntax alone

Offline and complete for numbers, times, keywords and yes/no. Rejected as
the only source: it cannot tell a list from one value for addresses, names
of items and compound values, which is where the costly mistakes are.

### C. Acceptance tests for every attribute

Proves what users see. Rejected as the only check: about 3,400 attributes
on many releases would take hours on routers for every change, and a test
only covers the values someone thought of.

### D. Syntax, probe and manual in a permanent check, acceptance tests for lists (chosen)

The syntax and the probe files are in the repository, so the check runs
offline in seconds on every change. The router is needed only when a
release or a menu is new. Acceptance tests prove the lists, where a wrong
type costs most.

## Trade-off analysis

D keeps four syntax dumps (about 5,500 lines each) and four probe files in
the repository, and a new release needs a CHR for its dump and its probe.
In return a wrong type no longer reaches users unseen, and the check costs
nothing on a change that does not touch types. The probe changes the router
it runs on, so it runs only on a CHR on 127.0.0.1. It puts back what it
changed and reports what it could not.

## Consequences

- Each new resource or attribute needs its type checked against RouterOS,
  and sometimes a probe run on a test CHR.
- `known_types.txt` holds the accepted exceptions. Its `todo:` and
  `(a)`/`(b)` lines are work still to do, which the check keeps visible.
- Group (c) fixes collect until the owner decides on a major release.

## Action items

1. [x] The syntax dump, the list probe, the manual's types and the check
   (pull request #23).
2. [ ] Give the 327 `not-probed` attributes a verdict: more sample values,
   and setup for each menu the probe cannot add an item to.
3. [ ] Acceptance tests for the list attributes (decision 5), generated from
   the probe files.
4. [ ] Fixes of groups (a) and (b).
5. [ ] The owner's decision on group (c).
