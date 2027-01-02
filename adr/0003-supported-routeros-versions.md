# ADR-0003: Supported RouterOS versions

**Status:** Accepted
**Date:** 2026-12-20
**Deciders:** forthal
**Amended:** 2026-12-20 — nested blocks that are not `Computed` are an
exception to decision 8: a block left out of the configuration is cleared on
the router.
**Amended:** 2026-12-21 — type changes that existing configurations cannot
survive (decision 7) do not wait for a 3.0: they ship in the 2.x line as
minor releases, with a state upgrader where the type in the state changes,
and say what to change in the configuration. Decisions 5 and 6 (removing
deprecated attributes, renaming or removing ones no release takes) still
name a major release; where they go instead is for the owner to decide.
**Amended:** 2026-12-22 — the owner decided decisions 5 and 6, still without
a 3.0: removing an attribute ships in a minor release with a
`BREAKING CHANGE:` footer, only after it was `Deprecated` in an earlier
minor release; a rename adds the new name and keeps the old one as a
`Deprecated` alias until it is removed that way. A type change of group (c)
stays as decision 7 says (a minor release, `feat`, with a `SchemaVersion`
bump and a `StateUpgrader`).
**Amended:** 2026-12-25 — decision 8: the state has only what the configuration
has, and an attribute that is removed from the configuration is cleared on the
router, or its removal is an error.
**Amended:** 2026-12-31 — decision 8: the attributes whose removal a plan hides
follow in steps, each in the release notes. The provider records first which of
them the configuration had.
**Amended:** 2027-01-01 — decisions 5, 6 and 7: the owner decided that
breaking changes make a major release after all, 3.0.0 being the next one.
This replaces the amendments of 2026-12-21 and 2026-12-22 where they name a
minor release; what they say about deprecations, aliases, state upgraders and
footers stays.

Records the policy the fork has followed since 2.0.0 (commit `21dfa2a`,
pull request #2).

## Context

MikroTik publishes RouterOS 7 in four channels: long-term, stable, testing
and development. In December 2026 they were 7.24.8, 7.25.3 and 7.26rc2
(testing and development were the same release). ADR-0001 builds the CI matrix
from these channels.

Before the fork, upstream claimed RouterOS 7.x and tested 7.12, 7.15 and 7.16:

- At the fork point, 29 test files gated steps with `testCheckMinVersion`/`testCheckMaxVersion`
  for releases from 7.1 to 7.20, and the provider kept aliases for old cipher
  names. While fixing 7.25 the fork added two more version paths (treating a
  failed removal of a vanished file as success in `routeros_file`, and a
  single-instance path for the OVPN server).
- CI tested only 7.12, 7.15 and 7.16, so most of those paths were never run,
  and nothing tested the releases people were installing.
- RouterOS renames and removes parameters between releases. Upstream pull
  requests sometimes removed the old attribute, which breaks configurations
  that still set it; upstream's maintainer proposed keeping removed
  attributes in the schema as deprecated (upstream discussion #958).

## Decision

1. **Tested releases** are the current release of each channel. Long-term
   and stable are supported: every test must pass, and the maintainer does
   not merge a change while one fails (ADR-0004). Testing and development are tested as an early warning: failures
   do not block a change.
2. **Forward compatibility.** A fix for a testing or development release may
   be merged before that release reaches stable, as long as long-term and
   stable still pass.
3. **No workarounds for older releases.** The provider follows the behaviour
   of the current long-term release and newer. Version gates for releases
   older than long-term were removed (`21dfa2a`: gates in 32 test files, by
   then including the fork's own, the cipher aliases and the two paths
   above); gates stay only where supported releases differ from
   each other (for example SSH keys, which 7.25 handles differently from 7.24).
   One exception: `routeros_bridge_mlag` is deprecated and keeps its pre-7.22
   behaviour for users still on older releases until it is removed.
4. **Renamed parameters.** A parameter RouterOS only renamed keeps its
   Terraform name; `routeros/mikrotik_resource_drift.yaml` maps it to the
   RouterOS name of each release, also for renames older than long-term. It
   is not deprecated: the attribute means the same thing.
5. **Removed or replaced parameters.** While a supported release still takes
   the old parameter, the attribute keeps working: it is converted to the new
   parameter in `routeros/mikrotik_compatibility.go` and marked deprecated.
   The conversion applies on every RouterOS version, with no version check.
   When long-term moves past the last release that took it, it may be removed
   in the next major release.
   *Amended 2026-12-22:* the owner decided there is no 3.0 for removals
   either. Removing an attribute ships as a minor release: its commit has a
   `BREAKING CHANGE:` footer, which `.releaserc` maps to a minor release and
   puts under "BREAKING CHANGES" in the release notes, saying what to
   delete from configurations. Only an attribute marked `Deprecated` (the
   `Deprecated:` field of terraform-plugin-sdk/v2, a warning in every plan
   that sets it) in at least one earlier minor release may be removed; one
   that was never deprecated is deprecated first and removed in a later
   minor release. When it may be removed stays as above: once long-term no
   longer takes the old parameter.
   *Amended 2027-01-01:* a removal makes a major release: `.releaserc` maps
   the `BREAKING CHANGE:` footer to one. The attribute is `Deprecated` in at
   least one earlier release, of any kind. People expect a breaking change in
   a major release, and a constraint such as `~> 2.0` then keeps it away until
   they choose it. Removals are collected, so that major releases stay rare.
6. **Attributes no supported release takes** (a misspelling, or a name
   RouterOS changed before long-term without a drift entry) never worked on
   them, so they are renamed or removed; that is a breaking change and goes
   into a major release.
   *Amended 2026-12-22:* a rename adds the attribute under the new name and
   keeps the old name as a `Deprecated` alias of it: the same RouterOS
   field, `ConflictsWith` the new name, so that a configuration sets one or
   the other, and both `Optional` and `Computed`, so that both read the
   field back and a configuration that moves to the new name plans
   nothing. The alias is removed later as decision 5 says (a minor
   release, after at least one minor release with the deprecation). An
   attribute removed without a new name follows decision 5 too.
   *Amended 2027-01-01:* the alias is removed in a major release (decision 5).
   *Amended 2027-01-02, by decision of the owner:* a name that begins with a digit, such as
   `3gpp_info`, gets no alias. HCL takes no such name, so only a `.tf.json` file could have it.
   It is renamed in a major release, and the record in the private data of an older state is
   read under the new name (`renamedAttributes`). A test refuses such a name in the schema.
7. **Type changes.** Widening a type so that every existing configuration
   still works (for example Int to String, so that `unlimited` or `disabled`
   can be set) ships in a minor release with a state upgrader and a test of
   the migration. A change that existing configurations cannot survive (for
   example a string becoming a list) is breaking and waits for a major
   release.
   *Amended 2026-12-21:* the owner decided that such a change does not wait
   for a 3.0; the 2.x line stays. Such a change (a string becoming a list,
   an optional attribute becoming required, a set becoming a list because
   its order means something, a list becoming a set because RouterOS sorts
   it) ships as `feat`, a minor release. Where the type in the state
   changes, a state upgrader turns the old value into the new one, with a
   test of the migration; an attribute that becomes required converts
   nothing and needs none. Its commit has a `BREAKING CHANGE:` footer, which
   `.releaserc` keeps a minor release, and the footer, the pull request and
   the release notes say what a user has to change in the configuration
   (for example `servers = "a,b"` becomes `servers = ["a", "b"]`). The state
   upgrader keeps a plan from failing on the old state; the configuration
   still has to be changed, so a release like this can need work from users
   of `~> 2.0`.
   *Amended 2027-01-01:* such a change makes a major release, like every
   commit with a `BREAKING CHANGE:` footer (decision 5). The minor releases
   from 2.5 to 2.23 that had such changes keep their numbers.
8. **Attributes left out of a configuration do not reset the router.** A
   resource changes only what the configuration sets; changing that would
   change behaviour for every user and is a breaking change.
   *Amended 2026-12-20:* nested blocks that are not `Computed` (for example
   `output` of `routeros_routing_bgp_connection`) are an exception. When a
   block is left out of the configuration, the plan shows its removal
   (`- output {...}`), and the apply clears the block's fields on the router.
   This also applies to a block that was never in the configuration, for
   example after an import. Before, the apply panicked. The descriptions of
   the blocks of the BGP connection, template, VPN and EVPN say so.
   *Amended 2026-12-23:* `inner_auths` and `outer_auths` of
   `routeros_user_manager_user_group` are an exception, too. Left out, they are
   cleared, and the plan shows it, unless `allowed_auth_methods` or
   `offered_eap_methods` (RouterOS 7.26+) is configured. The reason: they say
   how a user may authenticate, and a method that stays allowed after its
   removal from the configuration, with an empty plan, is the worse failure.
   Releases before 7.26 already did this.
   *Amended 2026-12-23:* `blackhole` of `routeros_ip_route` and
   `routeros_ipv6_route` is an exception, too. Left out, it is unset, and the
   plan shows it (`true -> null`). The reason: it is a flag that RouterOS only
   has or does not have, so a route without it in the configuration is a normal
   route, as RouterOS exports it.
   *Amended 2026-12-25 (the owner's decision):* the decision now holds for an
   attribute that was never in the configuration. One that is removed from it
   is cleared. Before, the plan showed `-> null` for both, and the apply sent an
   empty value, which RouterOS refuses for many fields and completes to some
   other value for a few.
   - *The state* has `null` for an attribute that the configuration does not
     have, if it is `Optional`, not `Computed`, has no `Default` and the provider
     does not hide its removal. The private data of the resource has the names of
     the configured ones, so that a state of an import or of an older release is
     told apart. A server around the one of terraform-plugin-sdk/v2 does this
     (`routeros/provider_left_out_attributes.go`).
   - *A `false`, `0`, `""` or `[]`* in the configuration counts as a value, also
     where the SDK takes it for none: it is written when it is new, and its
     removal is planned.
   - *What clears a field* was measured on routers and is in
     `routeros/mikrotik_clearing_rules.go`. Where no test router has the
     hardware, it is what RouterOS offers, the default in its manual or in what a
     router reported, or an empty value for a text or a list, as before
     (`assumedWays`). A field that RouterOS cannot clear, or for which there is
     no such source, is an error in the plan, and nothing is sent. So is the
     password of a RouterOS user: without one, anybody could log in.
     A `false` that RouterOS cannot clear is no value there: it only leaves the
     state.
     The error shows the value on the router only for `true` and `false`, words
     of a fixed list and the numbers of `publicNumbers`: any other can come from
     a sensitive variable, and the provider does not learn that. The warning
     below has only names.
   - *The first apply* after an import or an update from an older release clears
     what only the router has, and the plan warns and names it. What cannot be
     cleared stays then, without an error, so that an update of the provider
     never blocks a plan. The warning has first the attributes that protect the
     router or its clients (`protectiveAttributes`): the owner agreed to clear
     them like the others, and nobody must overlook it. It also names what the
     apply sets to a `Default` of the provider instead of the value on the router.
     *Amended 2026-12-25:* the first apply also clears a `false` or a `0`, and
     the warning names it, where the router has another value, or none, without
     the attribute: what clears it is `yes`, another number or an unset.
     Before, each `false`, `0`, `""` and `[]` counted as nothing there, so that
     a `conflict_detection = false` stayed, and nothing said so. This is no
     noise in each first plan: a new item does not report such a `false` or `0`
     (`TestAccNewItems`, for the types, actions and roles that can matter), and
     what the router does not report is `null` in the state (tried with 2.17.0
     and with an import). A value that was reset by hand on the router shows
     once. A `false` or a `0` that is the default, and each empty text or list,
     stay as they are.
     The default can depend on the item (`defaultBy`). `advertise` of an IPv6
     address is `yes` for a prefix length of 64. For any other it is `no`, and
     RouterOS refuses a `yes`, so there a `false` is the default. If the plan
     does not know the next address, the warning has `advertise (maybe)`. If
     the address changes to such a length, the update sends the `no` also for
     an `advertise` that was never in the configuration: RouterOS keeps the
     `yes` of the /64, and refuses the address for it. It never sends a `yes`
     for that reason.
   - *Blocks are not covered*, nor are the other exceptions above: left out, a
     block or an attribute in it is cleared also when it was never in the
     configuration, after the first apply as well. The warning of the first apply
     names them, as `input.filter`.
   - *Not changed:* attributes whose removal the provider hides
     (`AlwaysPresentNotUserProvided` and the like) and `Computed` ones keep the
     value of the router, and those with a `Default` are set to it, unless a
     `DiffSuppressFunc` hides the removal of those, too (26 on 2026-12-31).
   *Amended 2026-12-26:* `log` of the firewall rules that hide its removal is an
   exception. The plan shows `true -> false` when a `log = true` was in the
   configuration and is removed. The reason: the rule went on logging, and the
   plan said that nothing changed. The state keeps the value of the router, as for
   the others, and the private data has the name of the attribute if the last
   apply turned it on, or found it on, with `true` in the configuration
   (`offWhenRemoved` in `routeros/provider_left_out_attributes.go`). A `false` was
   not recorded until the amendment below, and changes nothing here: an apply that ended with an error keeps the name from before, and a
   refresh that finds the log off removes it. So a `log` that was turned on by hand
   stays on, and the first plan after an update changes nothing. One case is left:
   if a `log = true` goes off and somebody turns it on by hand, and no apply has
   refreshed the rule in between, removing the line turns it off. The same goes for
   an apply that ended with an error, in most cases only without `safe_mode`. The
   price: a rule that nobody changed since the update, or since an import, still
   shows nothing. The rules with a `Default` for `log` stay as they are.
   *Amended 2026-12-31 (the owner's decision):* what `log` does becomes the rule for
   all attributes whose removal a plan hides, `Computed` ones included. One that was
   in the configuration and is removed from it is set to what a new item has, and the
   plan shows it. One that only the router has stays, and the first plan after an
   update from a release without the record changes nothing. After that, each release
   that lets more attributes go this way also shows the lines that were removed before
   it, while the plan still hid them: its release notes have to say so, and how to keep
   the value. It comes in steps:
   1. *The record.* The private data has the names of these attributes that the
      configuration had in the last apply (`hiddenKey`), without their values, which can
      be secrets. A bool has its value there, and leaves the record when the router has
      another one: a removed line does not change what somebody has switched by hand.
      Any other attribute stays recorded, as it does for the attributes whose removal
      the plan shows today. No plan changes with this step.

      What the configuration has next to `ignore_changes` is not written, so an apply
      does not record it, unless it is the value of the router anyway. A record from
      before stays: the line was applied once. Not told apart is a map of which
      `ignore_changes` names only one key: the whole map is not recorded then.
      Nor is a line removed that has only got another name, as with
      `always_allow_password_login` and `password_authentication` of `/ip/ssh`: with
      one of its `ConflictsWith` in the configuration, an attribute is not reset.

      When a release shows the removal of an attribute that the one before hid, or the
      other way round, the record moves along with the first refresh (`carried`). But
      such a release makes a state no record when it has a value of that attribute that
      nobody configured: the first apply then clears it, with the warning. None of the
      attributes has moved so far. So one that moves to the generator stays hidden, and
      gets its value from step 3.
   2. *`enabled` of the services* (`services` in `routeros/provider_services_off.go`). A
      removed `enabled = true` turns the service off. The bandwidth test server is an
      exception: it is on in a new router, so that a removed line would turn it on. It
      stays as it is. So does the MAC ping server, which turned out to be on in a new
      router, too (7.24.8, 7.25.3 and 7.26rc4). `routeros_ovpn_server` is one of the
      services: its menu is a list, and a new entry is off on the same releases.
      If an apply of 2.24 has changed the resource after the line was gone, the record has
      no `enabled` any more: the plan shows nothing, the service stays on, and only
      `enabled = false` turns it off. A plan that replaces the resource warns, and one for
      a tainted resource does not, as the provider gets no state for it; in both the
      service stays on, except the web proxy and the SOCKS server.
      `routeros_interface_wireless_cap` stays until somebody has measured it: RouterOS
      turns that CAP on only with a wireless interface, which the routers of the tests
      do not have.
   3. *What has a measured way to clear it*, menu by menu, when the resource moves to the
      generator (ADR-0007). What has none stays on the router and the plan says nothing,
      as today. The description of each attribute says which value comes back, or that a
      removed line changes nothing. The generator takes the value from the measurements
      (`generatedNewValues`): what RouterOS reported for a new item on every release, and
      only if sending it, or an unset, brought it back. The state goes on to have the
      value of the router. A `Computed` attribute that a new item does not report stays,
      as the SDK cannot remove one.

      *Amended 2027-01-01, after a review:* the sentence is there for every attribute outside
      of blocks, also where the plan showed the removal before: the default of the provider,
      what clears it, an error or a replacement. Without one, the attribute goes back to
      what means none. The provider writes it only into the answer about its schema
      (`describeRemovals`), as a plan or an apply does not need it. The value is not sent to a
      release that does not have the attribute, as after a downgrade. And an apply that got
      no answer writes down what it wanted to write (`unreadKey`): the next refresh sees
      whether the router took it, and corrects the record. A secret is not written down.
      Terraform asks for the schema before the provider knows the release of the router, so
      that the sentences are those for the names of the oldest supported release, and a test
      plans the removal of every such attribute against its sentence on each release.

      *Amended 2027-01-01, after the second review:*
      - RouterOS cannot make an entry of an address list permanent again: it refuses an
        empty `timeout`, also in a new entry, ignores an unset, and keeps the entry dynamic
        with `0s`. So a removed `timeout` replaces the entry (`replacedWithout`). The address
        is not in the list between the two commands. An empty text in the configuration is
        the same as no line there, and is never sent: otherwise the create would fail after
        the old entry is gone.
      - A removed line with an empty text or list plans nothing when a new item has no
        value there either: there is nothing to set back.
      - The record is not only what the last apply had (step 1). A line that was removed
        while the router ran a release without the attribute stays in it, so that the plan
        sets the value back once the router is on the newer release again.
   4. *`disabled`*, everywhere, last and in a release of its own: an item without the
      line is on, so that a removed `disabled = true` turns on a rule or an account.
      One does so already: the plan has always shown the removal of `disabled` of
      `routeros_routing_id`, and the apply clears it.

      *Amended 2027-01-02, by decision of the owner:* this step is in release 3.0.0, with
      step 3, and not in a release of its own. People then read the first plan after a major
      update once, and not twice. What belongs to it:
      - The value is what RouterOS shows for an item that was added without `disabled`, on
        each release that the tests run on (`tools/schema_changes/new_items.txt`). Nothing is written for
        that, as the probe does not turn items on in many menus. Where that says that a new
        item is off, as in `/app` and the PPPoE client, it is a removed `disabled = false` that turns it off.
        Without a measurement, or with different answers, the value stays, and the page says so.
      - The record is that of step 1, and nothing else: a bool is set back only if the last
        apply had the line, and the router still has its value. So an import, an update from a
        release before 2.24, `ignore_changes` and a switch by hand turn nothing on.
        A plan that replaces the resource is another thing: the new item is what a new
        one is, and with `ignore_changes` nobody is warned. Terraform gives the first
        plan the value of the state as if the line was there, and then plans the new
        item without it, but shows only errors of that second plan.
      - An item that RouterOS made itself never was a new item. What its state marks as
        `default`, `builtin`, `dynamic` or with a `default_name` stays (`routerMade`). RouterOS does not
        mark each one: nothing tells the user `admin` from others.
      - The SDK gets the value before its plan, as if the line said so (`withSwitched`). The
        checks of a resource in a `CustomizeDiff` run there: a rule of a routing filter that
        goes on is judged as one that is on, and an XFRM interface is replaced.
      - The warning has the name or the comment of the item, its `.id` and the host in its
        summary, so that each of several items is named, and says in plain words what it means
        (`switchedItems`). It is also there for a plan that replaces an item without the line:
        the new one is on, whoever turned the old one off.

   The plan is there to be read, so only three kinds get a warning, too: a service that
   goes off, an item that goes on, and a connection that goes on without encryption
   (`encryptions`), because its line was removed or has an empty text now. The third came on
   2027-01-01, and the empty text after a review on the same day: such a tunnel
   works as before, so nobody notices that its traffic can be read, and Terraform hides
   the value of a secret in the plan. It is for the attributes that turn encryption on
   alone: `ipsec_secret` of most tunnels, `use_ipsec` of an L2TP client and
   `password` of a file sync, and for no other secret. The warning names the
   resource and the attribute, and the line that keeps things as they are. Terraform shows
   one of several warnings with the same summary, and in 1.17 without a hint of the
   others. So the summary has the host of the router, for one module with several of them.
   What stays merged is two routers behind one host name and the usual ports, and a
   `hosturl` that is not known in the plan; the lines of the plan show each resource. An
   `enabled`, a `disabled` or a secret that is known only in the apply warns there. Where the plan replaces an item with such a
   `disabled`, the plan warns and not the apply, which no longer knows the old item. The pages of the services
   recommend `safe_mode` (ADR-0006), and say what it does not cover. Those of the tunnels,
   the L2TP client and the file sync do not: a connection without encryption goes on, so
   Safe Mode undoes nothing.

   What RouterOS would refuse after a removed line is an error in the plan, as in the
   other cases: `allow_fast_path` goes back to `true`, which RouterOS does not take next
   to an `ipsec_secret`.

   Each attribute that a removed line sets back needs a decision: it protects
   (`protectiveAttributes`, `protectiveFalses`), or it does not, and why (`neverProtects`,
   or `harmless` in the own part). The generator stops without one, and a test looks at
   every resource. It also stops when the probe has no line about one that protects on a release
   that has it, not even that it could not tell. Before, such a line stayed hidden, and
   nobody noticed.

   The price is that of `log`: only an apply that changes the resource records anything.
   Who updates the provider and removes a line of a resource that nobody changed since,
   sees no change, as today. The same goes for an import. Blocks are not covered.
9. **Schema completeness.** Every field RouterOS reports gets a schema entry
   with the type and access RouterOS gives it (settable fields `Optional`,
   status values `Computed`); `PropSkipFields` is only for counters and
   transient values. `ROS_STRICT_SCHEMA=1` (ADR-0001) fails a test on a field
   without an entry, and `make schema-check` compares the provider with the
   schemas of every channel and of real devices (an RB5009 and a CRS310, read
   through a read-only user); `tools/schema_changes/known.txt` lists the
   accepted exceptions with a reason.
10. **Terraform.** The provider uses plugin protocol 5
   (terraform-plugin-sdk/v2), so every Terraform since 0.12 and OpenTofu can
   load it. Tests run on the newest Terraform 1.x only.
11. **Go.** The newest Go release, set in `go.mod`; workflows and the
    development container take the version from there.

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
| Test effort | One router per channel release (three in December 2026); CI runs x86_64 and arm64 (`module_testing.yml`, TESTING.md) |
| Code | One code path per resource, except deprecated ones; conversions only for supported releases |
| Value | Matches what MikroTik maintains and what users install |

## Trade-off analysis

C gives up users of releases older than long-term in exchange for tests that
match what people install and code without version branches. MikroTik itself
only maintains the channels, and long-term spans about a year, so the cut-off
moves slowly. Keeping removed parameters as deprecated conversions until
long-term moves on avoids breaking configurations in a minor release, at the
cost of carrying the conversions for a while.

## Consequences

- Users on releases older than long-term are not supported. The provider may
  still work for them, but nothing tests it, and they should pin a version of
  the provider that did.
- The code lost its gates and fallbacks for 7.8–7.20 and is simpler.
- Each time a channel moves to a new release, CI tests the new release on the
  next run; new fields or changed behaviour show up there first, usually on
  testing and development.
- Deprecations accumulate until long-term moves on; then a major release can
  drop them (*amended 2026-12-22:* a minor release; *2027-01-01:* a major one
  again, decision 5). Drift
  entries for plain renames stay.

## Action items

1. [x] Remove the version gates and fallbacks for releases older than
   long-term (`21dfa2a`).
2. [x] Rename or remove attributes no supported release takes (pull request
   #2, breaking, 2.0.0).
3. [x] Document the policy in `README.md`, `TESTING.md` and `AGENTS.md`.
4. [ ] When long-term moves to 7.25, review the deprecated attributes for the
   next major release. *Amended 2026-12-22:* a minor release; *2027-01-01:* a
   major one again (decision 5).
