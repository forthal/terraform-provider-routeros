# ADR-0007: Resources are generated from the dumps and an own part

**Status:** Accepted
**Date:** 2026-12-25
**Deciders:** forthal

## Context

A resource is mostly a copy of what RouterOS says about its menu: the names of
the arguments, their types, ranges and keywords, and the usual functions to
create, read, update and delete. 244 files with 38,206 lines have this by hand.
145 use `DefaultCreate` and its siblings, 45 the ones for a settings menu.
The dumps for ADR-0005 have the same facts, and a check compares the two, so
that a person writes what a tool then corrects.

RouterOS 7.25.3 has 206 menus with `add` or `set` that the provider lacks, and
7.26rc2 another 15. Read one by one, 158 of the 221 are configuration that a
test router has (121 items, 37 settings) with 1,668 arguments; 34 need hardware, and
29 are states that the router makes.

`tools/boilerplate` wrote an empty file from a name. It was used once: the next
RouterOS release, or a better pattern, needed an edit of every file by hand.

What the dumps cannot say was where the mistakes were until now: whether a
value is a secret, what `add` requires, whether a change replaces the item, what
clears a field, and whether an address argument takes several.

## Decision

1. **A resource has two parts.** The standard part comes from the dumps
   (`syntax/`, `lists/`, `added/`, `cleared/`, `addresses/`, `reads/`, `menus/`, `samples.txt`). The own
   part is
   `tools/schema_changes/resources/<resource>.yaml`: the descriptions, the
   answers to what no dump says, and the differences of this menu.
2. **The generator writes the whole resource**, as an ordinary Go file in its
   usual place, `routeros/resource_<name>.go`, with its test, the example and the
   import. They are in the repository, the Go files with "DO NOT
   EDIT" on top. A reader, a debugger, a code search and the review see the
   resource as before. The provider gets it from one more file,
   `routeros/provider_generated.go`: the list in `provider.go` stays one by hand.
3. **Own code stays in Go**, in `routeros/resource_<name>_own.go`: a state
   upgrader, a comparison, a `CustomizeDiff`. The own part names the function, and
   the compiler finds one that is missing.
4. **A gap stops the generator.** An unanswered question, an argument without an
   entry, and an unknown name are errors with the attribute in them. CI runs the
   generator and fails on a gap, and on a file that is not what it writes now. Nor
   does it write what does not compile, as it has the provider in it and could not
   start again.
5. **Secret by default.** An argument whose name sounds like a secret, by the list
   the tests of the provider use, is `Sensitive`. `not_secrets` with a reason
   changes that.
6. **Every difference from the standard has a kind and a reason**: `dump` (the
   dumps lack it or are wrong), `own` (this menu needs it), `old` (a habit of
   the provider that configurations may rely on). The same `own` entry in several
   menus belongs into the standard.
7. **An existing resource moves only when its schema stays the same.** A test
   compiles the generated file in place of the old one and compares the schemas.
   What the standard would do better stays as an `old` entry, and goes in a change
   of its own by the rules of ADR-0003.
   A command writes the own part of such a resource and proves it: `make own-part`.
8. **New menus** use the generator from the first batch. Each is probed on a test
   router first, and the generator does not replace that, nor the review.
9. **What clears a field is measured, or answered with a word that says it was
   not.** The probe measures each argument on two items or more that differ in their
   other arguments, each added without it, and with a value that a new item does not
   have. So `disabled` is not measured on an item that was added disabled, and a
   default that depends on another field gives no rule. The own part answers only
   where there is no measurement, and an answer that repeats or contradicts one is
   an error. These rules are in tables next to those of the resources by hand, which
   stay as they are. The acceptance tests try the measured ones again on each
   release.
10. **A value that can cut off or restart the router is named in the own part**
   (`careful`), and one place refuses to write it, for the probe as a whole. The
   generated tests use the safe values, too. A list in the tool has the fields that
   can restart, reset or lock out a router in any menu (`risky.go`), so that nobody
   has to remember them. A second list has the menus where the probe may enable an item
   at all. What is safe only on a disabled item is checked for each step of a test. So
   are interfaces: `all`, `dynamic`, `static`, `ether1` or "all but one" is only for an
   item that is disabled. A generated test holds to that in every menu, so that one
   without `disabled` never gets such a value; where the syntax offers nothing else, a
   person names an interface. The probe holds to it in the menus that have `disabled`:
   in the others it can write such a value for a moment, to an item of its own or to a
   setting that it puts back.
11. **The tests belong to what is generated.** One run of the generator gives the
   life cycle on a fake router (create, empty plan, change, a change behind the back of
   Terraform, a second item, import by ID and by name, the removal of each attribute)
   and the same test for RouterOS, with two different values for every attribute that
   has two. An attribute without them, and without a reason, is a gap. What is special
   about a menu is an entry in `test`, or a Go function that it names.
12. **The own part fits the resources that we have.** `existing: true` allows in it what a
   new resource may not have. What a hundred old resources have in common is a word
   (`habits`) with one reason in one place, and not a hundred `old` entries.

## Prototype

Three resources that exist and one menu that is missing, in
`tools/schema_changes/testdata/generated`. Nothing in `routeros/` changed. The numbers are
those of the first version, before the habits.

| Menu | Own part | Resource | Differences without own entries |
|---|---|---|---|
| `/ip/pool`, an item | 36 lines | 50 lines | 3: 2 `own`, 1 `old` |
| `/ip/upnp`, settings | 32 lines | 50 lines | 0 |
| `/radius`, a secret, defaults, a state upgrader | 80 lines | 149 lines | 17: 2 `own`, 15 `old` |
| `/ip/dhcp-server/alert`, missing | 32 lines | 63 lines | - |

- With the own entries the schemas of the three are the same as by hand: types,
  flags, defaults, descriptions, functions, and the values that a validation
  takes from a set of samples.
- None of the 20 differences is a fact that the dumps have wrong. The 4 `own`
  are the two state upgraders with their versions. The 16 `old` are six defaults
  (one is not the default of RouterOS: `timeout` has 300 ms, routers 1s100ms), the
  four comparisons these defaults replace, five validations that are missing or
  take more than RouterOS, and one missing description.
- What the dumps lack is in the answers, not in the differences: `ForceNew` of a
  pool's name, what clears each field, whether the order of `ranges` means
  something, which keywords are all there are, and for the missing menu, which
  has not been probed, what `add` requires and which arguments are lists.
- The four pass the common test on the fake router. With a made-up measurement the
  missing menu also passes the unit tests of the provider for its tables.
- The probe of a missing menu has run on a fake router only, so far. The workflow
  "Menu probe" runs it on the three releases in the pull request of this tool.

## The resources that exist

`make own-part RESOURCE=all` makes an own part for each of the 245 resources, generates the
resource from it, and compares the schemas. For 234 they are the same. By the number of
entries that are not the standard:

| Entries | Resources |
|---|---|
| 0 | 13 |
| 1 to 5 | 78 |
| 6 to 15 | 93 |
| 16 and more | 50 |

"The same" is every field of the schema, what a removal does, the values that a
validation takes from a set of samples, and the text of the functions: `ValidateFunc`,
`ValidateDiagFunc`, `DiffSuppressFunc` and `Elem` as they are written, with their
arguments. Formatting and the order of the words in a list do not count, and a shared
attribute stands for its own text. Every difference is an entry that a person reads, also
where the function may do the same: about half of them are own entries of the kind
`old`, and the others are a habit, a default, a release (`since`), or a removal that
stays as it is (`removal: old`). Not compared: what a shared function does inside,
functions around the resource, and what a removal does inside a block. The test of the
resource has to show that. Each own part also has questions for a person, 12 on average:
why an entry is there, two values for the test, why a field is not shown.

What made most of the difference is in the standard: blocks and maps, names that do not
follow from the argument, a function around the resource, items that the router makes,
shared attributes, the matchers of a firewall, and the habits. With the first version of the command
147 were the same.

11 stay by hand for now:

- 8 have no menu in the dumps, as a CHR lacks it, or no menu at all: `bridge_mlag`, three
  tables of the CRS switches, `interface_w60g` with its stations, `move_items` and
  `wireguard_keys`. A dump of such a device would unlock the first six;
- 3 change a shared attribute before they use it (`interface_bridge_filter`,
  `interface_ipipv6`, `routing_ospf_interface`). A small change of the Go file first
  unlocks each.

Two things that go with the moves:

- **Removals that the plan hides.** Where a resource is moved anyway, the plan can begin to
  show the removal of an attribute, as in a new resource. That needs the clearing value,
  and `-menu existing` of the probe measures those that have no source: 1,097 arguments in
  192 menus. It is a change of what users see,
  so it is not a part of the move with the same schema, but a commit of its own next to it.
- **The resources of certificates keep their own functions.** Signing, importing and
  renewing are no menu with values. The own part names the functions.

## Options considered

### A. Two Go files for each resource

The generator writes the schema map, and a file by hand changes it
(`s["timeout"].Default = "300ms"`). No new format, and all of it is Go. Rejected:
an attribute is in two places, so that neither file says what Terraform gets; a
misspelled name is a nil pointer when the provider starts and not an error of
the compiler; and the descriptions, which no dump may give (ADR-0005), need a map by
hand with every attribute anyway.

### B. An own part as data, and the whole resource generated (chosen)

One file to read for the result, one for the decisions. The price is a format of
our own, and Go expressions in it that only the compiler of the generated file
checks.

### C. The dumps in the provider, and the schema built at start

No generated files. Rejected: the schema cannot be found or read in the code, a
mistake shows only at run time, and the dumps (some 5,500 lines a release) would go
into the binary.

### D. A start that is then edited by hand

What `tools/boilerplate` does, with better input. The cheapest one. Rejected: the
next release cannot be generated without losing the edits, and the files drift
apart again.

| | A | B | C | D |
|---|---|---|---|---|
| Generate again and keep own code | yes | yes | yes | no |
| Review reads one complete resource | no | yes | no | yes |
| A user finds the code by the name of an attribute | half | yes | no | yes |
| A wrong attribute name is found | at start | by the generator | at start | by schema-check |
| A wrong function name is found | compiler | compiler | at start | compiler |
| Move one resource at a time | yes | yes | hard | - |

## Trade-off analysis

- A pull request has the change twice, in the own part and in the generated file. The
  second is there to be read, and CI proves that it follows from the first.
- The generator and `schema-check` read a type with the same code. A mistake there
  is in both, and only a router finds it. So the probe and the test on a router stay
  necessary for every new menu.
- golangci-lint leaves out files that say they are generated. `tools/helpers`
  does not, and the compiler and the tests do not either.

## Later uses of the own part

Not built. What each one needs from the format, and what stands in its way:

- **A data source for a menu.** Built: see the amendment of 2026-12-28.
- **A write-only twin of a secret (`*_wo`).** The generator knows every secret, so it can
  write the twin, its version attribute and the `ConflictsWith` for all of them at
  once: a part of the standard and no entry in the own parts, but for a secret that has
  none, with why. In the way: a name in the own part has to be an argument in the
  dumps, and a twin is none; the standard has to make the names, and the checks that
  compare attributes with the dumps have to know them. A secret that `add` requires
  can no longer be `Required`, as the twin can stand in for it: one more reason to
  decide this before many secrets are generated, though the change is compatible.
  *Amended 2027-01-02:* built for the first resource, in another way. The generator writes
  only the table of the secrets, for the resources by hand as well. The provider makes the
  twins from it, between Terraform and the resources, so no schema that is compared with
  the dumps has them (ADR-0005, decision 8).
- **New fields of the Wi-Fi resources.** This is the one that the format does not
  serve. These resources are by hand, with fields of other menus flattened into them
  and as blocks, and the generator writes whole files or none. Either they move first,
  which needs those blocks in the standard, or the fields are added by hand. A mode
  that adds to a file by hand is option D again. The probe helps in both cases: `-menu`
  measures lists, defaults and clearing of such a menu as well.
- **`/app`, `/app/settings` and the LTE settings** are ordinary batches. `needs` says
  what a router has to have (a device mode, hardware), and a menu that long-term lacks
  says its first release by itself. `/app` has containers behind it: what adding an
  item downloads and starts is to be looked at before the probe may run there. The
  dumps of a CHR have the LTE settings; whether it takes them without a modem, the
  probe tells.

The own parts of the first 23 menus showed what the format lacked: values and
exceptions for the test (`test`), a reason to leave out an argument (`left_out`), the
matchers of a firewall (`!` in front of a value, a mask, a list of ports, a time with a
range), the longest text, and menus without `add` or without `set`. All of it is in the
standard now.

## Consequences

- Easier: a new menu is an own part of some 30 lines and a probe. A new argument of
  RouterOS is one gap with its name. A better pattern is one change of the
  generator.
- Harder: whoever changes a generated resource has to know the own part, which the
  first line of the file names.
- The order of the work: the rules for clearing a field first, as the answers
  use the same words (`empty`, `none`, `no`); then the first batch of menus; then the
  resources that exist, those with the plain functions first.

## Action items

1. [x] The generator, `menus/`, and the prototype with its tests.
2. [x] The owner accepts or changes this proposal.
3. [x] The probe takes the path of a menu the provider does not have (`-menu`), and
   measures what clears each field.
4. [x] `make generate` writes the resource, its test, the example, the import and the
   registration; CI checks that nothing differs. `tools/boilerplate` is gone.
5. [x] The measurements and the own part are the source of the rules for clearing a
   field of a generated resource.
6. [x] The first batch of menus.
7. [x] A command that writes the own part of a resource that exists, and proves it.
8. [ ] The clearing values that have no source, measured on the three releases.
9. [ ] The resources that exist, in batches with the same schema before and after.

## Amendment 2026-12-28: data sources

A data source reads the items of one menu. The provider had 17 of them, written by hand, each a copy
of the names that RouterOS had on the day it was written, with types that a person chose.

1. **An own part of its own**, `tools/schema_changes/data_sources/<data source>.yaml`, and
   not a key in the one of the resource. Most menus with a data source have a resource by
   hand, and some have none: neither has a file in `resources/`.
2. **The fields come from `syntax/` and `menus/`**: every argument, and every field that only
   reading shows. The type is the one of the resource, so that a value fits where the resource
   takes it. A whole number is an `Int` only where RouterOS shows nothing else there, as one
   text would fail the whole read. The elements of a list are texts. A field that the resource
   lacks, such as a counter, is a gap until the own part has its type and a description. Another
   type than the resource has needs a reason.
3. **The name** is the one of the resource in the plural, written by a person, and the list
   in it has the last word of the name: `pools` in `routeros_ip_pools`, as `addresses` in
   `routeros_ip_addresses`. Names that exist stay.
4. **`filter` and `match`** are those of the other data sources, and RouterOS applies them.
5. **Secrets are left out**, and the description names them. Terraform cannot mark an attribute
   inside a computed list as sensitive, and would show it in every plan. The way out would be to mark
   the whole list, and then nobody sees the names either. A secret is what is one in the resource,
   and what sounds like one. The own part cannot bring one back.
6. **Only the fields of the data source are read** (`.proplist`). A large menu costs less, a
   secret does not leave the router, and a field that a later RouterOS adds is no warning for the user.
   A name in `filter` that is no attribute is an error: RouterOS would find nothing and not say why.
   The ones that exist read all fields and take any name, as before.
7. **The test is part of the common test of the resource**, on the fake router and on
   RouterOS, over both transports. After each step it finds the item by `match` and by `filter`, also
   with each flag, finds none for another ID or the other value of a flag, and compares each
   value with the reply of the router. A field in that reply that the data source neither has nor
   leaves out is an error. So a data source needs a generated resource, or names a test by hand.
8. **What each attribute means is in the resource.** Terraform does not show the descriptions
   inside a computed list, so there are none, but a link to the resource, except for the fields
   that the resource does not have: the description of the data source says what each of them is.

Not in it: menus with settings and no items, attributes in blocks, and menus that only show a state
(their fields are in no dump). The generator refuses them.

## Amendment 2027-01-02: the report about a new release

The dumps and own parts say how a resource is made. What a new RouterOS release asks of the
provider was still found by hand, from the list of `-r`.

1. **A report with tasks** (`-news`, `make routeros-news`), for a person or an LLM: what changed, which
   resource it concerns, the files, the commands, and when it is done. Markdown and JSON come from one
   structure and hold no time of day, so the same input gives the same bytes.
2. **The published schema is the source**, and not a CHR that CI starts. It has both architectures,
   and for most arguments the definition. It comes hours or days after the release, so the hourly
   watch looks again until it is there. A release that gets one too late, or never, is covered by the next report, which
   compares with the newest release before it that has a report. The full syntax comes from the menu probe,
   which a new resource needs anyway.
3. **The report never says "nothing new" without data.** When something stood in for a schema, or no source has the values
   of an argument for both releases, it says that it is not complete, and what is missing.
4. **Proposals, not decisions**: a public name or type, a secret, a field that can lock somebody out, and
   what a field protects (ADR-0003, decision 8) need the yes of a person. A field that protects and is
   gone is refused in the plan on that release, and not left out: a configuration that says more than the router does
   is worse than an error.
5. **CI only writes the report.** The workflow has `contents: read`, opens no issue and no pull request, and
   calls no LLM.
6. **Menus that we leave out on purpose** are in `tools/schema_changes/news/not_ours.txt` with a reason, as
   the arguments left out of a resource are in its own part.
