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

Order is measured by the probe on every release (`b,a` and `a,a` written
to every argument it found to be a list, each after one value alone, then
read back, and `a,b` too where `b,a` reads back as written, as RouterOS may
sort in an order of its own; then `b,a` over `a,b`, which RouterOS may
ignore). The same on 7.24.8, 7.25.3 (x86 and arm64) and 7.26rc2: RouterOS keeps
the order of about 110 lists and sorts about 74, and drops the duplicates
of about 76. A first measurement without the `a,b` write counted 37 sorted:
`enc_algorithms` of an IPsec proposal looked kept but is sorted. `servers`
of the NTP client looked sorted, but RouterOS keeps the order written and
ignores a write that only reorders the same servers (`order=ignored`): a
`TypeList` would show a change after every reorder. No `TypeList` attribute is sorted by RouterOS; one
drops duplicates (`request` of the IPv6 DHCP client). 49 `TypeSet`
attributes keep their order in RouterOS; for `dns_server` and
`wins_server` of a PPP profile it means something, and perhaps for
`eap_methods`.

Lists are not the only behaviour a type has to fit. RouterOS reads some
values back in another form than written (`192.0.2.1/32` for a sniffer
filter `192.0.2.1`, `10s,10` for a tunnel keepalive `10s`), requires
arguments the provider has optional (`vlan_id` of a VLAN), and gives a new
item values nobody set: its defaults, and values it picks (a name such as
`rtab-1`, a MAC address, a random port), which Winbox shows as set. A
picked value that is not `Computed` shows as a change in the next plan.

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
- **The MikroTik manual** (manual.mikrotik.com, CLI reference) gives a type
  for each argument, in a notation of its own (`multi { ... }` or `object`
  for a list; `super { ... }`, `composite` and `alt` for one value, often
  compound, such as `limit,netmask`), with the format and examples of a
  value. It can be behind RouterOS, and covers menus CHR does not have
  (switch chip, PoE, RouterBOARD buttons). Its developer guide (checked 2026-12-21) documents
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
   the order means something (DNS servers in order of use, which RouterOS
   keeps as given); a `TypeSet` where RouterOS sorts the
   values or drops duplicates, or where the order means nothing (interfaces,
   prefixes). A list whose order means something is never a set: Terraform
   would send it in its own order.

   Amended 2026-12-22 (the owner's decision): `time` of the firewall rules
   and of a simple queue (`8h-16h,mon,tue`) and `headers` of an IPv6 filter
   rule (`hop,dst:contains`) are lists although they are compound values:
   `["8h-16h", "mon", "tue"]`. `time` is a set, and the provider sends the
   hours first, as RouterOS needs them; `headers` is a list, as its match
   mode follows the last header. What RouterOS refuses (days without
   hours, hours without a day, a second range of hours, a match mode before
   the last header) fails at validate.

   Where RouterOS negates a list as a whole with one `!` (`!a,b`: the
   firewall matchers except `hotspot`, `dst_port` of the walled garden,
   `time` and `headers`), every value has the `!` in the configuration,
   `["!a", "!b"]`, and `terraform validate` refuses a mix. `hotspot` has a
   `!` per value in RouterOS too, so there a mix is allowed.

   Amended 2026-12-22: a yes/no **matcher with three states** stays a string
   that takes `true` and `false` (and `yes` and `no`). Without it a rule
   matches both, so not set, yes and no are three different rules.
   terraform-plugin-sdk/v2 hides the removal of `false`: it plans no change
   when a bool set to `false` leaves the configuration, and the rule would
   keep matching on `no`. The removal of a string is planned, and the provider
   unsets it. This is the case for `fragment` of the IPv4 firewall rules. A
   yes/no **setting**, which the router always has as yes or no, is a
   `TypeBool`; left out, it keeps the value it has on the router (ADR-0003,
   decision 8).

   Amended 2026-12-23: `arp_gratuitous` of the bridge filter is such a matcher,
   too.

   Amended 2026-12-25: the reason above is out of date. The provider now plans
   the removal of a `false` itself (`provider_left_out_attributes.go`,
   ADR-0003, decision 8), so a matcher with three states could be a
   `TypeBool`. These two stay strings: another type would change the
   configurations and states of users, and gains them nothing.

   Amended 2026-12-23 (the owner's decision): the provider takes only the
   full words of RouterOS, not an abbreviation that RouterOS completes (`no`
   for `none`). An abbreviation is refused at the plan with the full words in
   the message, as RouterOS reads the full word back and every plan would
   show a change. That holds next to a number or a time too, and in a list or
   an inline map. A number is the start of a word, too (`9` for
   `9-SIGKILL`, `5` for `5mhz`), except where the attribute takes numbers:
   where a dump shows a range or a time (`80` is no abbreviation of
   `802.2`), and for the priority of a bridge port (`0`). The words come from
   the syntax dumps (`tools/schema_changes/syntax`), and only the start of a
   word is refused: any other value goes to the router. So a keyword of a
   release without a dump works, unless it is itself the start of a word of
   the dumps; the README of `tools/schema_changes` says who notices that, and
   what to do. `make schema-check` fails for an attribute that takes an
   abbreviation. Attributes that also take the name of an item (an interface, a list, a queue, a chain,
   a mark) have no such check, as a name can be the start of a keyword.
   `known_types.txt` lists those that the dumps do not show to be names.
   `require` for `required` in a PPP profile stays for now, in line with the
   rule for renamed attributes (ADR-0003): it is the only word the upstream
   provider knows, and the plan shows no change for it, but a warning. A
   later release will refuse it.

   Amended 2026-12-24: the plan now refuses `require`, too, in all three
   attributes that took it (`use_encryption`, `use_ipv6` and `use_mpls`). The
   dumps of every release have only `required` there, and a hAP ax3 (7.25.3)
   completes `require` to it.
2. **Sources, in this order:**
   1. the syntax dump of a test CHR for every tested release
      (`tools/schema_changes/syntax/<version>.json`, `make schema-dump`);
   2. the probe on a test CHR, for what the syntax cannot tell
      (`make schema-probe`). In `tools/schema_changes/lists/<version>.txt`,
      per argument it wrote: list or one value (addresses, prefixes, names
      of items, symbols in the singular, and compound values, which may be
      lists too), the order and duplicates RouterOS keeps of a list, the
      values written and read back, and whether RouterOS hid or ignored a
      write. In `added/<version>.txt`, per menu: the arguments add requires
      (from its errors: `/console/inspect` marks none), and the values a
      new item gets, its defaults and those RouterOS picks (two items
      compared). From RouterOS 7.26, `print` with `.json` shows a list as
      an array even with one value or none, without writing anything; it
      is recorded for items the probe changes and for new items, gives a
      verdict where the probe has none, and on 7.26rc2 agreed with the
      probe on every argument both had a verdict for. 7.24 and 7.25 do not
      have it (they answer "unknown parameter"), so the probe decides
      there and 7.26 is only a hint. Where the syntax does not say what an
      argument takes, the probe writes values from the manual, tried on a
      test router (`tools/schema_changes/samples.txt`, with the arguments a
      value needs set first, such as `protocol=tcp`); an argument with one
      value only is written twice (`v,v`), which a list RouterOS keeps as
      text takes and one value refuses;
   3. the MikroTik manual, only for menus CHR does not have, or to settle a
      disputed case (`tools/schema_changes/docs_types.txt`). Each line links
      to its page, and a fix based only on the manual says so in its pull
      request.

   The router wins any conflict. A default the manual gives, or a new item
   on the router has, that differs from the provider's is listed
   (`-types -markdown`) but not changed (ADR-0003, decision 8): the
   provider adds no `Default`s. MikroTik's descriptions are not copied.
3. **The check is permanent.** `make schema-check` and the `Attribute types`
   step of the tool tests (on every change to `routeros/**` or `tools/**`)
   fail on a type problem and on an attribute only the probe can decide
   that has no verdict (`not-probed`), and on what the probe saw that the
   attribute does not fit: a set whose order RouterOS keeps (`set-order`,
   since only a person can say whether the order means something), a list
   RouterOS sorts or dedups (`list-sorted`), a value read back in another
   form that no `DiffSuppressFunc` takes (`normalised`), an argument
   RouterOS requires that is optional or the reverse (`required`,
   `not-required`), and a value RouterOS picks that is not `Computed`
   (`not-computed`); unless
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
   reads the order back from the router, and one value given twice is
   tested too. The tests are generated from the probe files
   (`go run ./tools/schema_changes -list-tests`), with the values the probe
   wrote and what it read back; a unit test keeps them in step with the
   files.
6. **New releases.** When a channel moves to a new release, its syntax dump
   and probe file are made on a test CHR of that release. Until then
   `make schema-check` warns that the release's types are not checked.
7. **Fixes follow ADR-0003, decision 7:** (a) widening, a minor release with
   a state upgrader; (b) a fix that keeps the type in the state, a patch
   release; (c) a change existing configurations cannot survive, which
   ships as a minor release (`feat`) with a state upgrader where the type
   in the state changes (ADR-0003, amended 2026-12-21: it does not wait for
   a 3.0; *amended 2027-01-01:* it makes a major release), and whose pull request and release
   notes say what to change in the configuration. Making an optional
   attribute required (`required`) is such a change: a configuration that
   leaves it out, such as an imported item or an attribute RouterOS fills
   (`instance` of a BGP connection, optional with
   `AlwaysPresentNotUserProvided` for configurations from before 7.20),
   fails to plan after the change.

8. *Amended and accepted 2027-01-02:* **Each secret that the provider sends has a
   write-only twin** (T-064; the owner: a must, for 3.1.0). The secret itself stays as it
   is, so no configuration has to change. Nor does a state, with one exception: the first plan with
   `-refresh=false` after the update of the provider shows an update without a change, as
   the twin is `Sensitive`. It stays so: without that, a plan would show a value that
   somebody writes into it.

   **The secrets today.** The provider sends 121 `Sensitive` attributes, 6 of them in the
   second names of five resources (such as `routeros_gre`). 13 more are only read.

   | Kind | Number | Twin |
   |---|---|---|
   | a text, `Optional` | 74 | as below |
   | a text, `Required` | 7 | as below; the secret becomes `Optional`, with exactly one of the two |
   | a text that the router keeps when its line is removed (`AlwaysPresentNotUserProvided`, and nobody has measured what a new item has) | 14 | as below; the private data says that the router still has it, so no refresh reads it into the state |
   | a text that is also `Computed` (keys of WireGuard, `ppk_secret`, `trap_community`) | 8 | as the row before; the plan has what follows from it, such as `public_key`, as not known |
   | a text whose change needs a new item (`ForceNew`) | 4 | the version needs one, too; `key` of `routeros_system_user_sshkeys` gets none: it is a public key |
   | a list or a set | 6 | a text as RouterOS takes it, `a,b`: the SDK has no write-only list |
   | the map `security` of WiFi and CAPsMAN | 4 | one for each secret in it, such as `security_passphrase_wo` |
   | in a block of `routeros_system_certificate` | 4 | next to the block, such as `import_key_file_content_wo`: the SDK has none in a set. `import.cert_file_content` gets none: a key belongs into the other one |

   **So far** the first four rows have their twins: 103 secrets in 71 resources. The other 18 follow, or stay without one where it
   cannot be made safe. The generator has the reason for each (`-write-only`), and the guide for users has the list.

   36 of the 121 have a `DiffSuppressFunc` of their own. None matters for a twin, as
   nothing is compared. Each check of a value (`ValidateFunc`) is there for the twin, too.

   **Names.** `password_wo` and `password_wo_version`, as in the providers of HashiCorp. The
   version is a whole number from 1 on, saved in the state. Each of the two needs the other
   one: without a version nothing would tell later that the secret is managed.

   **When it is sent.** When the item is new, and when the version is another one than in the
   state. Not with other changes, and not when only the secret is another one. With
   `ignore_changes` for the version, Terraform gives the version of the state to the plan and the one of the
   configuration to the apply. The apply takes that of the plan, and so does only what was shown. The same holds for
   everything else that decides whether a twin is sent: the secret itself, and the `name` of an LTE interface.
   Where the state has no version yet, the plan has a twin without one. That is an error, and it says to take the
   version out of `ignore_changes` for the first apply: nothing in the state would tell later that the secret is managed.
   With the twin and its version both ignored, a plan has neither. Where the secret itself goes from the configuration,
   that looks like its removal, and only the apply sees the twin. It refuses then, before it sends anything.

   **After a change that failed** nobody knows whether the router took the secret: the answer can be lost.
   The state then has the version 0, which no configuration can have, and no secret. So
   each next plan shows the version and sends again, also with the old one, and a refresh does not read the
   secret into the state. Saving the old version and a mark in the private data was the other way: the
   plan would then have nothing to show for the old version, as Terraform compares only the state.

   **Drift.** Nobody sees that the router has another secret, and the documentation says so.
   The provider never saves what the router reports while the state has a version.

   **Import.** The state has the secret that the login may read, as before: the provider does
   not know the configuration then. The first apply with the twin takes it out.

   **From the secret to its twin.** The plan shows `password -> null` and the version. The apply
   sends the twin and does not clear anything in between. Older states keep the secret, which
   the documentation says.

   **States of older releases.** Seven of the secrets were `Required`, and the private data named only what could be left
   out. So the state of an older release has such a secret and no record of it. It is a record all the same.

   **Removed lines** do what the removal of the secret does (ADR-0003, decision 8): it is
   cleared, it stays, or the plan refuses it, as for `password` of `routeros_system_user`.
   The plan shows only the number, so clearing gives a warning. One line alone is an error. An
   empty twin is an error, too: a missing value from a vault would otherwise clear the secret.

   **A secret that stays without its lines** is 22 of them: the router keeps it, and the private data has its name from then on
   (`write_only_left`). A secret with its name there is never read into the state, and no change of something else sends it. The
   plan warns. The name goes when the configuration has the secret itself or its twin again, and with a new item. After an apply that failed
   the names are those of the plan, and the other secrets have the version 0. A release before the twins drops the names with an apply, and reads the secret
   in each refresh. The next refresh of this one takes it out again, if the names are still there. An import has no private data, so
   it reads the secret, as for every other attribute. Hiding it there would hide, too, the keys that RouterOS has made, and
   those have to be in the state as before. *A version that stays in the state, without a line*, was the other way: each plan would show it.

   **Keys of WireGuard.** RouterOS drops the private key of a peer when it gets another public one alone. With the twin in
   the same version the provider cannot send both, so the plan refuses another `public_key`, and the apply does where the
   plan has not known it. Where the lines of the twin are gone, the plan shows the private key as not known, as it does for one in the state.
   The twins do not take `auto` and `none`: both compare with the key that is there, or make one that has to
   be in the state for others to use it. So `auto` is refused, too, where the key came from a twin.

   Where the plan refuses the removal, and the last apply with the twin failed (version 0), nobody knows whether the router has the
   secret, also not for a `routeros_system_user` that had none before. The plan refuses it then, too: letting it pass could leave a
   password that nobody knows of. The error says the way out, which is to take the resource out of the state and to import it.

   **Another item.** The `name` of an LTE interface selects the item of the router in place. With another name the twin is sent
   again with the same version, as the other modem has not got it (`itemChosenBy`).

   **Older Terraform.** Up to 1.10, and OpenTofu up to 1.10, a configuration with a twin is an
   error when it is checked, so the value is not saved by mistake. All else works as before.

   **Where it is.** One layer between Terraform and the resources (`provider_write_only.go`).
   It gives the resource the value of the twin as that of the secret, and takes it out of
   each plan, state and message. So resources by hand need no change, and the value is
   checked, sent, logged and refused like the secret itself. The generator writes the table of the secrets from the schemas
   (`provider_write_only_table.go`, `make generate`), so a new secret gets its twin with the next one. `Provider()` has no twins:
   the checks against the dumps compare only what RouterOS has.

   **A secret that stays** is not known to the provider, and the resource must not take it for
   missing: a check such as "no fast path with IPsec" would pass in the plan and fail in the apply, and
   a change of something else would send an empty one. So the resource gets a fixed text in its place,
   in the state, the configuration and the plan. It is never sent (the serializer leaves it out, and both clients
   drop a field with it) and is in no plan, state or message. A configuration that has it is refused, for the
   twin, for the secret itself and for the secrets without a twin.
   `TestWriteOnlySecretsOfAllResources` goes through every resource with such a secret, those
   with functions of their own included, and looks into each request and each byte of the answers.

   **A last check.** Whatever the configuration, the layer looks at its own answer to a plan and an apply before Terraform
   gets it: a twin in the attribute of the secret, or in the private data, is an error in place of the answer, without the
   secret. After an apply the state is saved all the same, with the version 0, as it has the ID of the item.
   Other attributes are not looked at: a name can have the same text as a short password.

   **Where else a secret can be.**
   - In the private data of a plan, where the SDK has the value before a `StateFunc` (the key of WireGuard): it is
     taken out. The apply makes the value again.
   - In what the provider reads and only shows, such as `default_credentials` of an app or `env_current` of a
     container: each `Sensitive` attribute that is only `Computed` is null while the resource uses a twin. Nobody can
     tell in general whether one of them has the secret in it, so this is for all of them, and it costs
     those outputs.
   - In the rules of other attributes (`AtLeastOneOf`, `ExactlyOneOf`, `ConflictsWith`, such as the
     two keys of a WireGuard peer): the twin is added. For `RequiredWith` the SDK has no "one of two", so the
     generator refuses such a secret. There is none today.

   **For the next step:** the 18 that are left. The generator prints each secret without a twin, with the reason.

   **Not done:**
   - *A hash of the secret in the state, to see a change of it.* Whoever has the state could
     try passwords against it, and most are short enough for that.
   - *The twin in place of the secret*, as in another fork: that breaks configurations.
   - *A warning for everybody who uses `password`* (`PreferWriteOnlyAttribute` of the SDK):
     it would be in each plan, for each item.
   - *Keys that the provider makes* (`routeros_wireguard_keys`) stay in the state. That
     needs an ephemeral resource, which the SDK does not have, only the framework.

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

D keeps four syntax dumps (about 5,500 lines each) and two probe files per
release (about 1,300 and 850 lines) in the repository, and a new release
needs a CHR for its dump and its probe (some minutes each).
In return a wrong type no longer reaches users unseen, and the check costs
nothing on a change that does not touch types. The probe changes the router
it runs on, so it runs only on a CHR on 127.0.0.1. It puts back what it
changed and reports what it could not: arguments that had no value before
and that RouterOS will not unset (17 on each release, on the items testenv
adds), which a CHR thrown away afterwards can live with.

## Consequences

- Each new resource or attribute needs its type checked against RouterOS,
  and sometimes a probe run on a test CHR.
- `known_types.txt` holds the accepted exceptions. Its `todo:` and
  `(a)`/`(b)` lines are work still to do, which the check keeps visible.
- Group (c) fixes ship one by one in minor releases with a state upgrader;
  each says in its pull request and release notes what users change in
  their configuration. *Amended 2027-01-01:* they make a major release, so
  they are collected and released together.

## Action items

1. [x] The syntax dump, the list probe, the manual's types and the check
   (pull request #23).
2. [ ] Give the `not-probed` attributes a verdict. Values from the manual
   (`samples.txt`) and the `v,v` write took them from 327 to 131, and the
   probe on a real test router (`-hardware`, a hAP ac3 LTE6: wireless, LTE,
   switch chip, buttons) to 109; left are menus no router here could add an
   item to (containers, bonding without ports, the rest of the switch chip,
   W60G), values the router does not show, and menus the probe leaves alone
   on purpose (`/ip/service`, `/ip/ssh`, `/user/group`, the clock, files).
   A hAP ax3 (the `wifi` driver, an IPQ-PPE switch chip, containers,
   `user-manager`, `zerotier`) took them to 92.
3. [ ] Acceptance tests for the list attributes (decision 5), generated from
   the probe files: the generator and the first six attributes are in pull
   request #23 (`routeros_dns` `servers`, `routeros_ip_dhcp_server_network`
   `dns_server`, `routeros_ip_pool` `ranges`, `routeros_ppp_profile`
   `dns_server`, `routeros_ip_ipsec_proposal` `auth_algorithms` and
   `enc_algorithms`); the rest to follow.
4. [x] Fixes of groups (a) and (b) (2026-12-24: `known_types.txt` has no line
   of these groups left).
5. [x] The owner's decision on group (c): it does not wait for a major
   release; (c) fixes ship as minor releases, with a state upgrader where
   the type in the state changes (2026-12-21, ADR-0003 decision 7 amended).
   *Amended 2027-01-01:* they make a major release.
6. [ ] Fixes of group (c), each with the change of configuration it needs
   in its pull request and release notes, including which sets whose order
   RouterOS keeps are lists (`set-order`).
