This utility compares the provider and RouterOS releases using the RouterOS
command tree (`/console/inspect`, all packages installed) that
[tikoci/restraml](https://github.com/tikoci/restraml) publishes for every
release, built on x86 and on arm64 CHR (arm64 has some menus x86 lacks, such
as Back to Home and ZeroTier); the two are merged. Schemas are downloaded on
first use and kept in `~/.cache/routeros-chr/schema` (or
`$ROUTEROS_CHR_CACHE/schema`). Versions can be given as numbers or as channel
names: long-term, stable, testing, development.

Check the provider against the supported releases (`make schema-check`, also
part of `make check`):

```
go run ./tools/schema_changes -check long-term,stable,testing,development
```

It lists every resource path and writable attribute of the provider that the
RouterOS schema of none of these versions has, and fails unless the mismatch is
listed in `known.txt`; it also fails on a `known.txt` line that no longer
matches anything, so fixed entries get removed. An attribute that only some of
the versions have (new in stable, not yet in long-term) is fine. `-v` also
prints the known mismatches and those of only some versions; `-uncovered`
lists RouterOS arguments the provider has no attribute for.

tikoci publishes a schema hours or days after a release, and leaves some
releases out. When the schema of a release is not there (HTTP 404), another one
stands in for it, and the log says which, and for which tree (x86 or arm64):
the syntax dump of the release in `syntax/`, if there is one; else the newest
earlier schema of the same series (rc2 for 7.26rc4); else the newest earlier
dump of the series. An attribute that is new after the stand-in fails until the
release has its schema or a dump (`make schema-dump`, below). The release is
skipped when there is no stand-in either (7.27beta1, the first of its series),
and after any other error: no connection or a 5xx after three tries, an answer
that breaks off or is no schema at once. The log says so, and what only that
release has counts as a problem. While a release is skipped, a line of
`known.txt` that matches nothing does not fail. `-r` compares the versions it is
given and has no stand-ins.

`known.txt` holds four kinds of exceptions: settings that exist only on
RouterBOARD hardware (switch chip, RouterBOARD settings), which no CHR schema
has (`path *` covers every attribute of a path); attributes the provider sends
under another name (`mikrotik_compatibility.go`); arguments of a command
other than add and set; and deprecated resources of a menu that no supported
release has any more (`routeros_bridge_mlag`). Anything else is a provider
bug: fix it instead. Deprecated attributes are not checked.

No CHR has a switch chip, PoE or RouterBOARD settings, so the check also
merges the schemas of real devices in `devices/`, which hold the add and set
arguments of the provider's menus. To add or refresh one, run the commands
that `-device-script` prints on the device as a user with only the `read`
policy (they only read), and import their output:

```
go run ./tools/schema_changes -device-script > device.rsc
# run each line of device.rsc on the device, e.g. over SSH, into device.txt
go run ./tools/schema_changes -device-import crs310-8g-2s-7.25.3 < device.txt
```

The devices are an RB5009UPr+S+ (PoE out, RouterBOARD settings) and a
CRS310-8G+2S+ (CRS3xx switch chip). CRS1xx/CRS2xx switch chips, wireless and
60 GHz radios stay in `known.txt`.

Compare two releases, for the provider's resources only:

```
go run ./tools/schema_changes -r long-term:stable -markdown
```

* `-r` - versions or channels to compare (`-r 7.24.8:7.25.3`)
* `-f` - resource path filter (`-f /routing/bgp/connection`)
* `-all` - output all changed resources, not just those present in the provider
* `-markdown` - output in Markdown format for copying to GitHub

## The report about a new release

```
go run ./tools/schema_changes -news 7.25.3:7.26rc4                 # two releases
go run ./tools/schema_changes -news testing                        # a channel or a version, and the release before it
go run ./tools/schema_changes -news testing -f '/certificate pem'  # one menu or argument
go run ./tools/schema_changes -news testing -news-out dir          # routeros-news-<version>.md and .json
```

It compares two releases as `-r` does, and the provider with both, and writes tasks
for a person or an LLM that works in this repository (TESTING.md, "The report
about a new release", says when CI does it). Markdown and JSON come from the same
data, and the same input gives the same bytes. The first tasks are about what the
provider sends already and RouterOS no longer takes. Then come new arguments, new
read-only fields, new menus, and menus without a resource that nobody has
decided about. What asks for no change is below the tasks, each with its reason.

- **Types** come from the syntax dump of the release, else from the definitions in
  the published schema, else from the dump of its series, else from the words that the
  console completes. The report says which, and where nothing says anything. The
  published definition does not say when it is the one of a part of the value (the first byte
  of an ESI): a dump of the series does, and then the report calls the type not certain.
- **What the probes measured** stands next to each argument. Without a verdict the task starts with a
  measurement.
- **Changed values** are compared in the published schemas, and where those say nothing (a quarter of the
  arguments of the provider) in the syntax dumps of the two series. What no source has for both is counted at
  the top, with the names in `values.not_compared` of the JSON, and the report then says that it
  is not complete: that holds for about 110 of 4600 arguments. So does a change since the newest dump.
- **The first release** of a new argument is looked up in the releases between the two: what came
  with 7.25.2 does not get 7.25.
- **A release without its schema**: the report says at the top that it is not complete,
  and what stood in. With a version or a channel, the other release is the
  newest one before it that has a schema or a dump.
- **What a person decides** (public names and types, secrets, fields that can lock somebody out, and what protects
  the router: ADR-0003, decision 8) stands in lines that start with "Needs a yes", with a proposal. A name that
  sounds like a secret is proposed as one. For a field that is gone the question is whether the router lets in
  more without it: then the plan refuses it on that release, and nothing leaves it out without a word.
- **Names, words and definitions of RouterOS are data.** They stand between backticks, without
  control characters and cut to a length, and a name that does not look like one is
  listed apart and never part of a command.

`news/` holds what a person maintains:

- `not_ours.txt`: menus without a resource on purpose, with the class and the reason. A menu that gets
  a resource has to leave the list (`TestNotOurs`).
- the recipes (`*.md`): how each kind of task is done. When a task showed that one is wrong
  or lacks something, correct it there: every later report has it. `TestNewsRecipes` checks
  that the files, targets, flags and names in them exist.

## Fields that can be unset

`unset/` has, for each release, the fields each menu of a resource offers to
unset: what `<menu>/unset value-name=` completes to, one menu a line. A name
such as `7.25.3-hapax3` is of a real router, which has menus a CHR lacks.
`TestUnsettableFieldsComplete` compares the files with the table in
`routeros/mikrotik_unset_fields.go`, and `TestAccUnsetCompletions` the file of
the release with the router. It prints a line for each menu that differs: `+`
is a field only the router has, `-` one only the file has. For a release
without a file it only logs the differences to the newest file, but it fails
when the table does not fit: a field that can be unset and is not in it, one
that a read empties and this release cannot unset, or no answer at all. A
release with a dump in `syntax/` needs a file here, too.
A field that only newer releases can unset is not cleared on the older ones
(`unsettableSince`).

## Commands and read-only fields of a menu

`menus/` has, for each release, the commands of every menu that `add` or `set`
takes arguments in, the fields that only reading shows, and those that can be
unset, also for menus the provider does not have. It comes from the command tree
and needs no router; a release with a dump in `syntax/` needs a file here:

```
go run ./tools/schema_changes -menu-dump 7.25.3
```

## Generated resources (ADR-0007)

A generated resource has an own part, `resources/<resource>.yaml`, that a person
writes. The rest comes from the files here. `make generate` writes, for each own
part:

- `routeros/resource_<name>.go`, and the data of its test in
  `routeros/resource_<name>_lifecycle_test.go`, with the test function. A test by
  hand of the same name is an error: what is special in it goes into `test`;
- `examples/resources/<resource>/`: the example, and the import as a block and as a command;
- its lines in `routeros/provider_generated.go`: the resource, what clears its
  attributes, which can be unset, and the first release with an attribute; and in
  `routeros/provider_generated_test.go` the items on which the tests try that on
  a router.

It writes nothing while an own part has a gap, or when the provider would not
compile. A resource that has no own part any more goes, but for its example.

**The write-only twins of the secrets** are no part of a resource or an own part. `make generate` reads the
secrets (`Sensitive`) of the provider, generated and by hand, and writes them into
`routeros/provider_write_only_table.go` (`-write-only`). The provider makes `password_wo` and
`password_wo_version` from that table, when Terraform talks to it: `Provider()` has none, so the checks that compare
it with the dumps do not see them (ADR-0005, amended 2027-01-02). `writeOnlyProblem` in `write_only.go` knows the kinds of secrets
that a twin cannot stand in for yet. `go run ./tools/schema_changes -write-only` prints each secret that the provider sends and that
has no twin, also one inside a block, with the reason. The guide `write_only_secrets.md` has the same list, and a test compares them.

**The import of the resources by hand** comes from here, too. Write only the commands into
`examples/resources/<resource>/import.sh`, one for each way, such as `"name=lan"` and `"*1"`.
`make generate` puts the best one first, adds the comments, and writes the same ID as an `import`
block to `import-by-string-id.tf`. A value `xxx` becomes what the example has. Other comments stay,
below the commands. `TestImportExamples` in `routeros/` tries each ID on the import of the provider.
It fails where a resource has no example, where the example does not have the value of the ID, and
where the ID is a secret, as Terraform shows it in the plan.

After a merge that brings resources from another branch, write all of them again:

```bash
make generate && make docs && go test ./routeros -run TestImportExamples
```

For a resource by hand that is new, or has a wrong `import.sh`, the first command or the test says
what to change.

`TestGenerated` runs in CI and fails on a gap and on a file that is not what the
generator writes: change the own part, never the file.

The tests are a part of it, and not an extra: the test creates the item, plans
again, changes every attribute to a second value, changes the item behind the back
of Terraform, adds a second item, imports it, and leaves out each attribute. Without
a router it runs on a fake one (`go test ./routeros`), with `TF_ACC` on RouterOS. A
request that RouterOS does not answer in 30 s ends the test, which names the request, waits
for the router and removes what it had added. An
attribute without two values, and without a reason in `test`, is a gap.

An argument that is a secret needs one thing by hand: `TestSecretItems` fails until
`secretItems` in `routeros/provider_hidden_secrets_acc_test.go` has it, with an item
on which the test sees that RouterOS hides the value, or `secretsNotRead` has the
reason why nobody can.

### A new menu

1. Probe it, on the three releases. Either start the workflow "Menu probe"
   (`gh workflow run menu_probe.yml -f menus=/ip/socks`) and put the files of its
   artifacts here, or use a test router:

   ```
   make testenv-up VERSION=7.25.3 NAME=probe PACKAGES=all
   make schema-probe NAME=probe MENU=/ip/socks,/ip/dhcp-server/alert
   ```

2. Write the start of the own part, and answer each `TODO` in it:

   ```
   go run ./tools/schema_changes -generate /ip/socks > tools/schema_changes/resources/routeros_ip_socks.yaml
   go run ./tools/schema_changes -generate routeros_ip_socks   # the gaps that are left, or the files
   ```

3. `make generate`, then `make docs`.
4. The tables by hand, where a unit test asks for a line: a secret is in `secretItems`
   or `secretsNotRead` (`TestSecretItems`, see above) and in `log_mask.go`; a name that
   only sounds like a secret in `notSecret`. Where RouterOS offers to unset a field, the
   files in `unset/` need the line of the menu: `TestAccUnsetCompletions` prints it.

If the probe cannot add an item, or wants another one next to it, write a first own
part with only `menu` and `setup`, and probe again: `needs` are items of other
menus, `set` are arguments that `add` needs and does not name in its error, or that
name an item of `needs`, and `other` are arguments for a second item of another kind.

### A resource that we have

```
make own-part RESOURCE=routeros_ip_address   # on the screen
make own-part RESOURCE=all                   # into a new folder, with a report
```

The command reads the schema of the provider, the Go file by hand and the dumps, and
writes the own part. It then generates the resource from it, compiles it in place of
the one by hand and compares the two schemas; each difference becomes an entry, until
there is none. Nothing in `routeros/` changes. The first line of the result says whether
the schema is the same. What only a person knows is a `TODO`, which the generator
refuses: why an entry is not the standard, why a field is not shown, two values for
the test. If `test_values/own/<resource>.yaml` exists, `needs`, `careful`, `setup`
and `test` come from there. What the generator refuses in the test is a line with
`TODO` at the top. Code from inside the function of the resource is printed as
`resource_<name>_own.go`.

Probe the menu before the move (`-menu existing`): a rule of the own part (`removal`)
is not the same as a measured one. The first apply after an update treats a yes, no or
number differently (`zeroIsSet`), and `TestAccClearFields` tries only what was measured.

To move the resource:

1. put the own part into `resources/`, and answer the `TODO`s;
2. delete `routeros/resource_<name>.go`, its line in `provider.go`, and its test by hand:
   what that one checks, and the common test does not, goes into `test`.
   A second name for the resource in `provider.go` stays, but the generator does not compile
   without the function: take that line out, and put it back after step 5 has written it.
   The test gets the name `TestAcc<Name>Test_basic`: `TestGenerateLifecycle` has the names
   of its examples in a list;
3. delete its line in `provider_lifecycle_coverage_test.go`, one less in `olderTests`,
   and `test_values/own/<resource>.yaml`;
4. delete the entries of its menu in `mikrotik_clearing_rules.go` and
   `mikrotik_unset_fields.go`, and in the tables of
   `mikrotik_clear_fields_menus_test.go` and `mikrotik_unset_fields_menus_test.go`. A
   resource by hand of the same menu needs them: then both move together;
5. run `make generate`, `make docs` and `go test ./routeros ./tools/...`. In the
   documentation only the import may change.

In the file the command writes, `existing: true` allows what a new
resource may not have: `old` entries, `habits` and `default`. The resources of
certificates keep their own functions.

It stops, with the reason, at a menu that no dump has, and at a function that does
more than fill `resSchema` and return the resource.

### The own part

| Key | What it has |
|---|---|
| `resource`, `menu`, `docs`, `description` | Its names, the page of the manual, and a text for the documentation. In a new resource for a menu without `add` the generator says that a destroy leaves the values. With a `DeleteContext` in `extra` the text has to say what a destroy does |
| `file` | Another name for `resource_<name>.go`, where a file by hand with other resources has that one: `tool_graphing_settings`. Not one that Go builds on some systems only, such as `a_linux`. The generator never writes over a Go file by hand: it stops, names the file, and nothing changes |
| `example` | `resource.tf`, as `terraform fmt` writes it |
| `required` | What `add` refuses to go without, only where the probe has not measured it |
| `replaced` | The attributes whose change needs a new item, each with why; or `{}` |
| `secrets`, `not_secrets` | A secret that the name does not tell, and a name that only sounds like one, each with why |
| `ordered` | Where the menu has `move`: whether the order of the items means something |
| `removal` | What clears an attribute, only where neither RouterOS offers an unset nor the probe has measured it: `empty`, the value to send, `keep` (the router keeps it, and the plan shows nothing), `depends` (on another field: write the rule into `neededWith` or `defaultBy` of `routeros/mikrotik_clearing_rules.go`), `unknown` (the plan refuses the removal), `never` (the same, where the probe has shown that RouterOS reports every value it takes and nobody knows the default: the error then names `terraform taint`), or `unset` where RouterOS offers one and nobody has measured that it clears the value. In a new resource `unknown` is only for what the probe has tried and could not measure: probe the menu first. A value that the syntax does not offer is an error, as it can be a typo; one that RouterOS takes all the same is `"value xyz"`. Only with `existing`: `hidden` (the comparison hides the removal. Where the probe has measured what a new item has, the provider sets the attribute to that when the configuration had it before: `generatedNewValues`, `routeros/provider_removed_lines.go`. Without a measurement the router keeps the value. Next to it, `keep` leaves the value on the router also with a measurement) and `old` (as the provider has it without a rule; for an attribute that is always replaced, where RouterOS offers an unset and the resource reads it itself) |
| `skipped` | Read-only fields without an attribute: counters, with why |
| `left_out` | Arguments and fields that the resource does not have at all, with why |
| `harmless` | Attributes that protect the router in another menu, or that a removed line sets back to what a new item has, and why they do not protect here. Without it the generator stops: the attribute goes into `protectiveAttributes`, and a rule with matchers into `noMatchers` (`routeros/provider_protective_attributes.go`). Each menu with `add` and an argument `action` counts as such a rule, also without `chain`; one that is none says so for `action` |
| `not_shown` | Arguments that RouterOS takes and never shows, such as the comment of `/system/ntp/key`, with how that is known. The state keeps the value of the configuration, or the plan would show the same change after every apply; the documentation says that Terraform cannot see it on the router, and the test does not look for it there |
| `in_use` | In a menu without `add`: attributes that name an item of another menu, and what RouterOS does when that item is removed while it is in use. A destroy leaves the name on the router, and Terraform then removes the item: `/queue/interface` points to a queue type that is gone. The generator stops where the dumps look like a reference, which they do not always (`default-profile` of a VPN server), or where `words` is `open`, and nobody has measured it (`reads/`, below). With an item for it in `setup` (`needs`, and its name in `other`) the probe finds the answer, and the entry goes: the generator writes the answer into the description, and into the example where it refers to such an item |
| `rename` | Attribute and argument, where the name does not follow: `romon_id: id`. Also a name of older releases that the provider translates on every release of the dumps (`routeros/mikrotik_resource_drift.yaml`): `name: list` of `/container/envs`. The schema then says nothing about it |
| `blocks` | What `export.filter-chain` is in: `type` is `list` (a block, with `export.filter_chain` in `attributes`) or `map` |
| `adopted` | A menu without `add`: `by` which attribute (`name`, `interface`) the resource takes over the item of the router, and `why`. The attribute is required, never sent, and another value is another item. The test has one value for it, twice, and `careful` for it says which items the probe may change. Where another command makes the items (`generate-key` of `/ip/ipsec/key/rsa`), write `CreateContext` and `DeleteContext` in `extra`: the resource then makes and removes them, `by` is what an import finds one by, and the test is that of other items |
| `wrap` | A call around the resource, with `_` in its place: `firewallRule(_)` |
| `meta` | Fields of the provider's own in the schema, such as `MetaSetUnsetFields` |
| `import_by` | The attribute that the example of the import finds the item by, instead of `name`. The example has a plain text for it |
| `existing` | `true`: the resource was there before the generator |
| `needs` | What a CHR lacks for the tests: `package`, `arch`, `device_mode`, `hardware` |
| `setup` | What the probe and the tests on a router need to add an item: `needs`, `set`, `other` |
| `careful` | Attributes where a value can cut the connection of the probe and the tests, or restart the router: `only` has the values that are safe, `disabled` those that are, too, while the item is disabled, and `why` |
| `attributes` | The description of each, and `list`, `order`, `words` or `read_only` where the generator asks. `use` is a shared attribute (`PropVrfRw`), `type` and `since` say it where the dumps do not, `absent` is why there is an attribute that no dump has. `reads` has a value that RouterOS shows otherwise after a write, and why that is no change in every plan (`reads/`, below). `quiet` says of a list, only where the probe could not add an item, whether an add leaves it out when it is empty. Only with `existing`: `habits` and `default` (`habits.go`) |
| `test` | Values, configuration and exceptions for the test: see below, and TESTING.md |
| `probe` | Open questions for a measurement; no effect |
| `extra` | Fields of the resource, such as `StateUpgraders` |

An answer that changes nothing in the generated files is an error, as its author takes it
for what the resource does: `removal: {"no": [enabled]}` did nothing next to `PropEnabled`, and
a removal left a server running. The generator takes each entry away once to find them, and
says what decides instead. `list`, `order` and `words` can repeat what the probe has measured, and are an
error only where they say something else.

In a new resource for a menu of settings, `enabled` (or `disabled`) is what runs a service. When
it is removed from the configuration, the plan shows it and the service goes off, also where a new
router has it on. No answer in `removal` is needed. To leave the service running instead, say why:

```yaml
attributes:
  enabled:
    description: Run the server.
    own:
      - {kind: own, set: DiffSuppressFunc, to: AlwaysPresentNotUserProvided, why: ...}
```

A resource with `existing` keeps its schema: there a removal leaves the service as it was. Except for a menu
in `services` (`routeros/provider_services_off.go`), such as `/ip/upnp`: when the last apply had
`enabled = true`, its removal turns the service off.

Which value a removal brings back, the generator writes into the description, from `cleared/` or `removal`: "Removing the
line sets it back to `1468`." Leave it out of the text. It says nothing where that is no value (`0`, `none`, `no`, an empty
text), where the own part makes the attribute required, or where the comparison of the attribute hides the removal, as
`AlwaysPresentNotUserProvided` and all that call it do (`TimeEqual`, `HexEqual`): then a removal does nothing. For
`keep` it writes: "Removing the line changes nothing on the router." Leave that out of the text, too. A list
that RouterOS never leaves empty, such as `port` of `/ip/proxy`, where it shows 8080 then, gets `MinItems: 1`: an empty
one would be a change in every plan.

What the documentation says is checked, too. A `routeros_...` in a description or in the example has to be a
resource or a data source of the provider, or have an own part. In a new resource a text in the example that begins
with a number, such as `10M`, has to be written like one of the values of the test or of the probe, unless the
attribute has a check: RouterOS can refuse another form, or show it in another way.

Some arguments take words and any other text (`method` of `/ip/proxy/access`): RouterOS then keeps `GE` for `GET` as
a value of its own, and the rule never matches. The generator asks for a `ValidateFunc` in `own` that takes the full
words only, or for `abbreviation=` in `known_types.txt` where the other text is the name of something, such as a chain.

### The values of the tests

The generator makes up two values from the syntax and from `samples.txt`: words that
every release has, and IPv4 where an argument takes both kinds. The rest is in `test`:

```yaml
test:
  values:
    vrf: {object: /ip/vrf}            # two items of another menu, see objects.yaml
    server: [[none], [none, {object: /interface/bridge, item: b}]]
    timeout: [10s, 1m30s]             # the second is not the default: the test removes it
  spelled:
    timeout: {as: 90s, why: RouterOS writes it in minutes.}
  defaults:
    refresh_interval: {as: 3600, why: RouterOS shows it after an unset.}
  from:
    - {release: "7.26", why: The word is new., values: {mode: [auto, fast]}}
  apart:
    - why: Only a jump has a target.
      with: {action: jump}
      values: {jump_target: [lifecycle-1, lifecycle-2]}
```

- `objects.yaml` has the ready items: bridges, certificates, VRFs, address pools and
  so on. `{object: menu}` stands for the first and the second, and adds them to the
  configuration. Interfaces, VRFs and interface lists have one set of names in RouterOS,
  so the items of each kind have names of their own, and a name twice in `config` is an
  error. For a list it is the first alone, and then both. An item that is not
  there goes into `config`, with `{ref: expression, is: value}`.
- `{lookup: function, offline: value}` is a value that only the router knows, such as
  the name of its radio. The function is in the own test file, and the tests without a
  router have `offline`.
- `next_to: {group: {interface: bridge}}` is for the test of what clears an argument, where RouterOS takes it
  only in one write with another. `with=` in `samples.txt` is for one that has to be there before.
- `skip` names a step of the common test (TESTING.md), with the reason.
- What `careful` or `risky.go` does not allow is an error in each of these places, and
  one that is safe only while the item is disabled wherever a step enables the item or
  leaves `disabled` out. Such an attribute takes no `lookup`, and a `ref` only to
  another resource. One without any safe value goes to `untested` by itself, with the
  reason of `risky.go`.
- A value that RouterOS takes only next to another one (`with=` in `samples.txt`)
  gets a test of its own when the generator made it up, and is an error in `values`:
  move it to `apart`. Such a test keeps what `add` requires, and a fixed `disabled`.
- `action: jump` needs a `jump_target` in the same test, and keeps it in every step:
  RouterOS adds no such rule without a target.
- `address` and `src_address`, and other pairs like it, take only two addresses of
  the same kind: a mix is an error.

The fake router takes everything: what else goes together only RouterOS knows.

An entry in `own` of an attribute, or in `extra`, is a difference from the standard.
It has a reason (`why`) and a `kind`:

- `dump`: the dumps do not have it, or have it wrong;
- `own`: this menu needs it;
- `old`: a habit or a mistake of the provider that configurations may rely on.

What many old resources have in common is no entry but a word in `habits`, with its
reason in `habits.go`: `unchecked` (any value passes), `uncompared`, `computed`,
`read_only`, `required`, `optional`, `no_description`.

Code goes into `routeros/resource_<name>_own.go`, and the own part names the
function.

### What the generator does by itself

A mistake that showed in one resource is a rule for all that are new:

- An address (`addresses/`, below) gets the comparison and the check that fit what
  RouterOS did with it.
- An argument that `add` refuses to go without (`missing =options=`) is required. In a
  resource that has always had it as optional the documentation says so, and the test
  gives a value in every step.
- A reference that RouterOS does not take from a new item at once (`late=` in `added/`)
  makes the resource try again (`waitForReference`). One release that says so is enough.
- An empty list in a new item sends nothing, unless a new item has values there on some
  release. Where the probe has not added an item, `quiet` has to say it.
- `invalid` and `inactive`, which RouterOS changes by itself, are no attributes. An entry
  in `attributes` brings one back.
- `raw_value` next to a `value` is sensitive.
- A value that RouterOS reads back in another form, or not at all, stops the generator
  (`reads/`, below).
- An argument that a new item without it has as `*0`, which names nothing, is required.
  `setup` needs a value of it in `set`: RouterOS may not even remove an item without one.
- A private key is compared as the number that it is (`sameTrimmedKey`).

### Three states of an answer

Each question to RouterOS has one of three states, and the generator never takes one for another:

| State | In the files | The generator |
|---|---|---|
| Measured | the answer | uses it, and an answer in the own part next to it is an error |
| Not measured | `unknown # why`, or `by@?=why` | stops, with the reason |
| Nothing there | no line, or no word about it | stops: `the probe says nothing about it` |

In the last two a person answers in the own part. So a menu that nobody has probed does not look like
one that RouterOS has no surprises in. `TestEveryAnswerHasThreeStates` goes through all kinds: what
`add` requires, lists, what clears a value (an unset that RouterOS only offers is no proof), addresses,
and each question of `reads/`, which the generator asks only of a resource without `existing`: one
that was there before keeps its reads as they are. A new kind needs its entry there. One is still without the third state:
`late=` in `added/` stands only where RouterOS took a value late, and nothing tells an argument that it
took at once from one that nobody asked.

### Values read back

`reads/<version>.txt` has what RouterOS showed after each sample value, and after each
value that the probe tried in order to clear the argument:

```
/ipv6/dhcp-relay delay-threshold 0=none 10s=10s
/queue/interface queue default-small=default-small removed@/queue/type=(number)
/ipv6/firewall/raw icmp-options 0=0:0 128:0=128:0 new@0=0
/tool/sms allowed-number +447700900001=+447700900001 ... by@channel= by@polling= by@port= ...
/tool/sms secret by@?=it%20is%20a%20secret,%20... # it is a secret, ...
```

`(absent)` is a value that RouterOS took and does not show. The probe does not tell of
values that RouterOS refuses. A value read back in another form is a change in every plan.
The generator knows the comparisons of the standard (`TimeEqual`) and those of `addresses/`,
and stops at what they do not take:

- **Another form**: a `DiffSuppressFunc` in `own` that knows both. The test then has the
  value as RouterOS shows it in `test.values`, and as a person writes it in
  `test.spelled`. Or a `ValidateFunc` that refuses the value, and why in `reads` of the
  attribute.
- **The same value with a part added** (`0=0:0`, `none=none:exact`): a question about what the
  value means, and no reason for a comparison, also where `own` has one. The probe writes each
  value over another one, and RouterOS can keep the part of that. So it adds a new item with the
  value, too: `new@0=0` says that a new rule keeps `icmp-options=0` as it is, and `0=0:0` that
  the code is of the `128:0` before. Without the answer of a new item the generator stops, also
  at a reason in `reads`; `askLater` is for arguments from before the probe asked. Then a
  `ValidateFunc` asks for the part, an update writes it (`sendFull`), or `reads` says why nothing
  is hidden. What the value alone does is not in `reads/`: for `icmp-options` the counters of
  rules told that a type alone matches every code, also behind a `!` (`icmpType` in `routeros/`).
- **Taken, and not shown**: a check that refuses it, or a comparison with no value, and why in
  `reads`; or `not_shown` for an argument that RouterOS never shows.

`no` for a name, a time or an address is unlikely, and the generator does not ask about it:
RouterOS reads it as no value, `none`, for interface lists, `auth-key`, `alert-timeout` and
`delay-threshold` (7.24.8, 7.25.3 and 7.26rc4). The probe writes it only to clear the argument,
and no syntax offers it. A resource gets no code for it. Where the attribute has a check of its
words, the plan refuses it.

When a value is two in one (`64k/64k`), the generator says only what RouterOS showed. It
does not guess what the other half means: the name of the field does not tell.

`by@argument` is what a setting shows after a write of another one alone, where that changed it:
`/tool/sms` loses `allowed-number` with every write without it (`by@channel=`: an empty value, and
`(absent)` where `print` leaves it out). `by@*=(kept)` says that it kept its value after the writes
that the probe made, and those are one value for each other setting: another value can still change
it. It stands only at a setting that had a value, and after a write that changed what `print` shows
of the other one: a `0` that is the `never` already there proves nothing. `by@?=` has the reason why
nobody knows: RouterOS refused every value next to the others, `samples.txt` has only one, the write
changed nothing, it is a secret, or a field of `risky.go`. Then nobody knows either what a write of
this one does to the others, so a `(kept)` there says nothing about it.

It is the last step of a menu, for menus with settings, and not with `-hardware`. The probe gives
all settings a value that they do not have, in one write, writes each alone, and compares the
others. That takes a setting which is empty at the start, too, also where nothing is known to empty
it again: the router of a run is thrown away, and may keep that value (the log says so). The
measurements before it leave such a setting alone, and have `unknown` with the reason.

The generator asks under `reads` of the attribute, for `by@*`, what the resource does about a value
that is lost, and for `by@?` how you know, where nobody has asked, above all for an attribute that
protects the router. A setting without any `by@` counts as not asked, also in a menu that nobody has
measured; `askOthersLater` is for menus from before the question was there.

An argument whose values nobody has read back is a gap, too, with the reason of the probe where it
has one. A verdict in `lists/` is such an answer: `read=` is there only where a value came back in
another form, and `hidden` is a value that RouterOS does not show. `"?"` under `reads` says how you know what RouterOS shows, as for `enabled` of `/ip/socks`,
which the probe does not write. `name`, `comment` and `disabled` are not asked: the tests find each
item by the first, and write all three.

`removed@menu` is what the argument had after the probe removed the item of that menu that it
named: `(number)` (`*8`, which names nothing), `(kept)` the name of the item, `(removed)` its
own item went, too, `(not removed)` RouterOS refused, `(absent)`, or a value. The probe asks
only where it can add such an item: `setup` has it in `needs`, and its name in `set` or `other`,
or in the samples. It leaves alone the fields that can cut off the router (`risky.go`). In a menu
with `add` the answer is only for the record, as a destroy removes the item with the reference first.

`make schema-check` compares `reads/` with the resources that are there, too, as the kind
`normalised`.

### Addresses

`addresses/<version>.txt` has what RouterOS showed after each way to write an address:

```
/interface/bridge/filter src-address 192.0.2.1=refused 192.0.2.77/24=refused 192.0.2.1/32=192.0.2.1/32 192.0.2.0/255.255.255.0=192.0.2.0/24
```

The probe asks each argument alone, on an item of its own: with two in one item RouterOS
names only the first one that it refuses. One with an interface behind the address in
its syntax gets `fe80::1%bridge`, too. An answer has `%25` for `%`, as in all files of
the probe. The syntax does not tell, and arguments of one menu differ: `arp-src-address`
of the same rule keeps `192.0.2.77/24`. The generator takes the first comparison and the
first check (`AddressComparisons` and `AddressChecks` in
`routeros/provider_schema_helpers.go`) that agree with every answer, and without one it
is a gap. `router.example` is no address: an argument that takes it gets no check.
Without an answer the generator stops, for an IPv4 address as for an IPv6 one: measure
it, or have both a `DiffSuppressFunc` and a `ValidateFunc` in `own` (`to: ""` for none).
So it is in menus with settings and menus without `set`, which are not asked. A list
needs only the first. A list gets `addressListEqual` where RouterOS only writes an IPv6
address in its short form, and is a gap where it does more. A `DiffSuppressFunc` or a
`ValidateFunc` in `own` next to an answer is an error: most are a guess from before it.
One that is right all the same says why, with `despite:` and what the answers give
(`despite: singleHostEqual`, or `none`). Where the answer depends on another argument,
as for a binding of the DHCPv6 server, it is `unknown`.

### What clears an attribute

`cleared/<version>.txt` has what the probe measured, one argument a line:

```
/ip/socks port cleared ways=1080 value=1 items=as%20found,others%20changed new=1080,1080
```

`ways=` are `unset`, `empty` or the value to send, the best one first. An argument is
measured on two items or more that differ in their other arguments. Each was added
without it, and the value written first (`value=`) is one that a new item does not
have, so the measurement cannot prove only what the probe sent. A way counts when it
gives each item what it had without the argument (`new=`). `differs` is a default
that depends on another argument, `never` one that nothing clears, and `unknown` has
the reason why there is no verdict. In a menu with settings the export tells what is
a default.

`never` has what RouterOS said to each way. Where a new item does not report the
argument, and RouterOS took a value and reports that, it is `unknown`: `no` may be the
default all the same, as for `log` of a firewall rule, and a person has to say so. The
date and the time of the add (`start-time` of a scheduler) are no default either, and
nor is a value that a new item has from the router at hand: the name of the router,
`*0` and other numbers that RouterOS gives, and the arguments of `routerValues` in
`clear_probe.go`, such as `cache-entries`, which depends on the memory. All of these are
`unknown`, and the generator refuses such a number as a value to send.

An item that was there before the probe, or a menu with settings, has to be as before
afterwards. So the probe first writes the value that an argument has once more, which
changes nothing, and leaves it alone where RouterOS refuses that. One without a value it
writes only when it is known to lose it again: the menu can unset it (`menus/`), or a
measurement has cleared it with an unset or an empty value (`cleared/`). All others are
`unknown` with that reason, such as `speed` of an Ethernet port.

The probe also reads each argument of such an item before and after, for `lists/` and
for `cleared/`, those that print does not show with `get`. What differs it puts back
once more, and what still differs is in the report and fails the run: RouterOS can take
the old value and ignore it, or have changed another argument, too. An argument that
neither print nor `get` shows is not compared: the log lists these, and the probe does
not write them. An empty answer of `get` counts as no value where RouterOS says a type
for it, and as no answer otherwise. A change of another item, or in another menu, is not
compared, and nobody sees it. The two forms in which RouterOS shows a private key of
X25519 count as one key (`sameAsBefore`); every other secret has to be the same text.

A secret of such an item the probe never writes, not even the value it has read, as that
can be a mask or another form of it. Where it can add an item it leaves alone the ones
of the router that have a secret, and measures on its own. A menu that `menus/` does not
have it takes for one with `add`. What is a secret says the provider, and the name of
the argument where it has none (`secrets.go`). So the secrets in a menu with settings,
such as `/tool/romon secrets`, become `unknown` when they are measured again: keep the
line that `cleared/` has.

An item that the probe added can lack what RouterOS needs to remove it: `/ipv6/nd/proxy`
takes one without an interface, and shows `*0`. Before the probe gives up, it writes a
sample to each argument that names no item, and removes the item then.

A menu without `add`, such as `/queue/interface`, is measured like settings, on two of
the items that the router has: those that the own part allows (`adopted`, and `careful`
for that attribute). They are put back, and no other item changes. If the router has only
one of them, an argument needs others next to it that can change, or it stays `unknown`.
If the probe may change none, each argument is `unknown` with that reason, and nobody has
to run it again: `removal: unknown` is then taken. Where the items show their own default
(`default-queue`), what the probe found on two of them is not the one of the others: the
provider gets no rule, the attribute has to be `Required`, and `TestAccClearFields` checks
that writing the default of the item brings it back.

The probe enables an item only to measure `disabled`, and only in the menus of
`enabledMenus` in `risky.go`, where an item with any values does nothing. Elsewhere
`disabled` stays without a measurement, and the report says so: an enabled VRF, dot1x
server or queue with the sample values takes the connection away. An enabled item
never gets `all`, `any`, `static`, `dynamic` or `ether1` for an interface in a menu that has
`disabled`. The probe changes the router, as for the lists below: use a test router.
What `careful` does not allow it never writes, wherever the value is from: an argument
is then measured with the safe values, or not at all. Write `careful` before the first
probe of such a menu.

Such a value never reached RouterOS, so it is no answer of RouterOS: where a verdict
takes it, the argument is `unknown`, with "the probe does not write ..." as the reason,
and so is what `add` requires. A list keeps its verdict without `order=` or `dup=`, with
the reason after `#`. To have it measured, add the value to `careful`, if it is safe: an
empty value, or a list the other way round (`b,a`) and with one value twice (`a,a`).

With `-menu` the probe fails when it has measured nothing in one of the menus (with
`existing`: in none of them) and should have. The files are written all the same, with
the reasons. These do not count, and are `unknown` with the reason, unless the router gave no
export or did not show the item while the probe measured: then the measurement itself has
failed, whatever else the menu has answered:

- a menu of settings that has said whether a write of one changes another (`by@` in
  `reads/`; a `by@?` alone does not count);
- a menu with one argument, and none that `add` requires, which was written and read: the measurement takes two items
  that differ in another one;
- a menu where other arguments were read, and those that are left took no value of the
  probe: there was nothing to clear. One that took a value counts, as the measurement
  itself has failed then;
- a menu that the release lacks, or that the probe leaves alone (`probeSkipPaths`, such
  as `/system/watchdog`): it is skipped, and what an earlier run measured stays;
- a menu without `set`, such as `/ip/ssh/known-hosts`: every change needs a new item, so
  nothing clears an argument;
- a menu where it may change no item. In those of `ownItemPaths` it changes only an item
  that it has added: the others in `/app` are the apps of the catalog;
- a menu where the router takes no new item in its device mode;
- a menu where all that is left takes a value that the probe does not write, such as
  `disabled` in `/ipv6/nd/proxy`.

A menu that no release has is a typo, and stops the probe before it writes anything.

`risky.go` has the fields that can restart, reset or lock out a router in any menu,
such as `watch-address` of the watchdog, with the values that are safe. The probe and
the tests keep to them without an own part, an own part may allow less and never more,
and `disabled` gives way only to an own part that names it, or the chain of a firewall
rule (`safeBy`).

`-menu existing` stands for the menus of the provider with an argument whose clearing
value has no source: a plan cannot show the removal of such an argument. An argument
that `cleared/` has as `unknown` is measured again, one with a verdict is not.
`-menu existing-again` measures every menu of the provider, also with a verdict: after a
change of the probe, to see that its verdicts are the same and that it puts everything
back. Leave the files in `cleared/` where they are for it: the probe reads there what it
can put back. Read the difference before you commit it: a verdict that is `unknown` now is
not wrong, the probe is only more careful. At its end every run names the answers of earlier
ones that it has not itself (`answer(s) of an earlier run that this one has not`): RouterOS
refused the value this time, or an own part allows less. A reason must not take the place of
a measurement without a word, so put such a line back, unless the measurement was wrong, as
the `max-neighbor-entries` that depends on the memory of the router. An answer that is there
in part counts as well: one of two values, one item of three. The probe
writes its files after each menu, so that a run that is stopped, or takes more than
three hours, keeps the menus that are done.

### What a new item has for disabled

`new_items.txt` has one line a menu, for the resources by hand, too:

```
/interface/vlan 7.24.8=false 7.25.3=false 7.26rc4=false
/ip/route 7.24.8=-/false 7.25.3=-/false 7.26rc4=-/false
```

`-` is no answer: many menus show `disabled` only for an item that somebody has turned on
or off. Behind the `/` is what `get value-name=disabled` says then. From this the generator
writes what a removed line sets `disabled` to. A menu without a line, or with different
answers, keeps its value. `removal: {keep: [disabled]}` in an own part does that, too.

The probe does not measure this, as it would turn items on in each menu. The acceptance
tests do: each one that adds an item without `disabled` compares it with the file, and
fails with the answer to write (`routeros/provider_new_items_test.go`). A new resource with
`disabled` gets its line that way: run its tests in CI, and write what they say.

### The tests of the generator

`testdata/resources` has the own parts of three resources that the provider had by
hand (`/ip/upnp` is generated now) and of a menu that it lacks, and `testdata/generated` what the generator writes
for them. `TestGenerateSameSchema` compiles these files in place of the ones in
`routeros/` (`go build -overlay`) and compares the schemas: they are the same with
the own entries, and `testdata/generated/differences.txt` has what differs without
them. `TestGenerateLifecycle` runs the common test of the resources on them, and
`TestGenerateNewMenu` the tests of the provider's tables on the menu it lacks. After
a change: `go test ./tools/schema_changes -run TestGenerate -update`, and read the
difference.

## Generated data sources

`make generate` also writes the data sources with an own part in
`data_sources/<data source>.yaml` (ADR-0007, amendment of 2026-12-28): the Go file, the
line in `generatedDataSources` and the example. `make docs` writes the page. A new one starts with three keys, and the
generator says what is missing:

```yaml
data_source: routeros_ip_pools
menu: /ip/pool
attributes:
  available: {type: Int, description: how many addresses are left} # The resource does not have it.
  total: {type: Int, description: how many the pool has}
  used: {type: Int, description: how many are in use}
example: |
  data "routeros_ip_pools" "dhcp" {
    filter = { name = "dhcp" }
  }
```

| Key | What it has |
|---|---|
| `data_source`, `menu` | Its name, the plural of the one of the resource, and the menu |
| `list`, `function`, `file` | Other names than the last word of the name, `DatasourceIpPools` and `datasource_ip_pools.go` |
| `description` | What else a user has to know. The standard text names the menu, the resource and the secrets that are left out |
| `left_out` | Fields without an attribute, each with why. Secrets are left out without an entry |
| `attributes` | `type` (`Bool`, `Int`, `List`, `Set`, `String`) and `description` of a field that the resource does not have: the page says what it is. With `why`: another type than the resource has, or a field that no dump has |
| `example` | `data-source.tf`, as `terraform fmt` writes it |
| `test` | A test by hand, where the menu has no generated resource |
| `existing` | `true`: it was there before the generator. It reads all fields, and `description` is the whole text |

Give a number the type `Int` only where RouterOS never shows a word there: one such item fails
the read of all. A flag that RouterOS reports without a value (the syntax dumps have no value for it, as
for `blackhole` of a route) needs a line in `datasourceFlagWords`
(`routeros/provider_datasource_filter.go`), or `filter` finds nothing: the common test
of the resource, which reads the data source after each step, fails without it.
`TestAccDatasourceFlags` asks a router for the flags of the data sources, also for those that only
RouterOS sets. It leaves out the firewall data sources, which have a `filter` in each section, and
the flags with `exactFlag` in `datasourceFlagWords`, such as `allow_dual_stack_queue` of a lease.

## Attribute types

`-check` (and `-types` alone, which needs no download) also compares the type
of every writable attribute with what RouterOS takes. The restraml schemas
only name the arguments, so the types come from dumps of
`/console/inspect request=syntax` and `request=completion` of every add and
set argument, read from CHR with all packages and kept in `syntax/` (one file
per release, one argument per line, so a diff between releases shows what
changed):

```
make testenv-up VERSION=7.25.3 NAME=dump PACKAGES=all
make schema-dump NAME=dump     # go run ./tools/schema_changes -syntax-dump
make testenv-down NAME=dump
```

A dump of arm64 CHR (`ARCH=arm64`) is kept as `<version>-arm64.json`: it has
packages x86 has not (ZeroTier).

From the syntax tree of an argument the check reads whether it takes yes and
no, whole numbers and their range, a time interval, keywords, or a list
(`X[,X*]`, `(max N times)`). A value that is only part of a compound one
(`Address[/Prefix]`, `Start[-End]`) does not count on its own. Where the
symbol of the syntax ends with the argument's name (`UploadMaxLimit` for
`max-limit`) or its definition is compound, the syntax describes only the
first part of the value and the argument is not checked. Any other symbol
(`Generator` for `trap-generators`, `Percent` for `random`) is still
checked, value by value; some of those are compound values after all
(`Min` of `signal-range`, `Count` of `dst-limit`), and `known_types.txt`
says so with `ok:`. A list cut short (`802.2 | arp | ... | ...`) gives the
keywords shown and the completions as values RouterOS takes, but not a
closed set; neither does an argument without syntax, only completions.
Items testenv adds (`ether1`, the interface list `list`, the certificate
`ssl`) are references, never keywords; names every router has (`default`,
`main`, `full`) are values RouterOS takes, and make the set open: other
items of the kind can be named.

The syntax does not say whether an address, a prefix or an interface may be
a list. The list probe finds out on a test router, on an item of the menu
(adding a disabled one where the menu is empty), and restores the item
afterwards. Every write is read back, as RouterOS may answer a write with
success and change nothing. It sets one value and asks RouterOS scripting for
its `:typeof`: `array` means a list (`list`), even with one value. Otherwise
it sets the second value alone, so that a refusal of the two is the comma's
and not a bad second value, then both (`v1,v2`): refused, or taken and not
kept, means one value (`single`); both read back means a list RouterOS keeps
as text, or one value that may hold commas (`both`, which the check takes
for either); no verdict is `unknown`. With one sample value only (the
syntax names one keyword or item) it writes it twice (`v,v`): refused means
one value, as the lists RouterOS keeps as text take a duplicate (they keep
or drop it) and the others are arrays to `:typeof`; kept twice means
`both`; read back once is `unknown` (a list that drops the duplicate, or
one value). It changes the router, so it runs only
on a CHR (`board-name`) on 127.0.0.1 that has the certificate template
`routeros-testenv`, which `make testenv-up` adds (a tunnel to another CHR is
on 127.0.0.1 too), over the API as the dump. It puts back
what it changed and reports what it could not: an old value it cannot write
back counts, even when an unset works, as that would leave the default. Ctrl-C
stops it after the argument it is on, put back first; a second Ctrl-C quits at
once. A command the router does not answer in 2 minutes closes the
connection and stops the probe. Stopped, it writes nothing. It writes
`lists/<version>.txt` anew (with `-f`, only the lines of those paths; a file
it cannot read stops it, as it would drop the other paths), which the check
reads like the dumps:

Menus a CHR has no hardware for (wireless, LTE, the switch chip, LEDs) can
be probed on a real test router, one at a time on a cable to ether1:

```sh
# on the router, after /system reset-configuration no-defaults=yes:
#   /ip address add address=192.168.88.1/24 interface=ether1
#   /certificate add name=routeros-testenv common-name=routeros-testenv
export ROS_PROBE_HOST=192.168.88.1 ROS_USERNAME=admin ROS_PASSWORD=...
go run ./tools/testenv provision-hardware   # the items of make testenv-up
go run ./tools/schema_changes -syntax-dump -hardware hapac3
go run ./tools/schema_changes -list-probe -hardware hapac3
```

`-hardware` names the router in the files (`7.25.3-hapac3`). The probe
refuses a CHR with it and a real router without it, an address outside the
private networks, a router without the marker, and one whose address is not
on ether1 itself, has ether1 in a bridge, or has firewall filter or NAT
rules (the default configuration): it leaves alone only what names ether1.
`provision-hardware` adds the items of `make testenv-up` (the certificate
`ssl`, `bridge`, the pool `dhcp`, `wg1`, the interface list `list`) and, on a
router with the `container` package and device-mode `container=yes`, the
image of the container test (see below): without
them the completions of a bare router (`all, dynamic, none, static` for an
interface list) look like keywords, and with the default configuration its
names (`defconf`, `default-dhcp`) would. The names of its interfaces
(`wlan1`, `lte1`) are references too. It talks HTTPS to a router that has
`www-ssl`, plain HTTP only when nothing listens on 443 yet (a router
without a certificate), and turns `www` and the plain `api` off once
`www-ssl` answers, as both would send the password in clear; the dump and
the probe of a real router use `api-ssl` (8729), which it turns on. None of them checks the certificate, the self-signed one provisioning
makes (`InsecureSkipVerify`): TLS keeps the password from someone who only
listens on the cable, not from one who answers in place of the router. The
address must be IPv4. With `-hardware` the probe leaves PoE and power-cycle alone
(but `power-cycle-ping-address` with `-poe-port`, see "Menus behind a guard"), and
never changes the CPU port of a switch chip (`switch1-cpu`), through which
ether1 reaches the router. The name must also match the router's
`board-name` (`hardwareBoards` in `hardware.go`: `hapac3` is
`RBD53GR-5HacD2HnD`, `hapax3` is `hAP ax^3`), checked before anything is
written, so the files of one router never get the verdicts of another.
Only a `!trap` of RouterOS counts as a refusal; any other error (EOF, a
reset, a `!fatal`) counts as a lost connection, and the probe writes
nothing.

A real router's device mode
([manual](https://manual.mikrotik.com/docs/system-information-and-utilities/device-mode/#change-device-mode))
locks `/system/routerboard/settings` (all but `auto-upgrade`): `routerboard`
is `no` in every mode until enabled. A change then fails with `failure: not
allowed by device-mode`, while writing the value the router has is taken.
This is RouterOS's own lock, not a provider bug, and the resource docs say
so (with the console steps). `/system/device-mode/update routerboard=yes`
(only that: an update that names `mode` replaces every per-feature setting)
lifts it only once confirmed on the router itself, within the activation
timeout (5 minutes by default, `activation-timeout=`): a press of the reset
or mode button, or a cold reboot (unplug the power; a plain reboot cancels
the update, and some end-of-life devices take only the power cycle). The
router reboots after; `/system/device-mode/print` then shows
`routerboard: yes` and `attempt-count: 0`, and `print config` lists
`routerboard: yes` among the settings that differ from the mode. The probe
never changes the device mode. On a locked router the refusals of the
RouterBOARD settings are `!trap`s like any other, so each argument gets an
`unknown` line ("refused: ... not allowed by device-mode") and stays
`not-probed` in `known_types.txt`. The hAP ax3 (mode `advanced`) refused
them so until the owner enabled `routerboard` on it; probed again then,
all three are `single`, each written back right away and all three as
before at the end, with no reboot.

The check takes the files of a real router as one more release
(`7.25.3-hapac3`), and a verdict of its probe settles `not-probed` for every
release: a CHR cannot add an item to those menus, so it never has one. Its
findings carry its name. The first is a hAP ac3 LTE6 (RBD53GR-5HacD2HnD,
32-bit ARM, the `wireless` package, two LTE modems, a switch chip), also in
`devices/` as `rbd53gr-5hacd2hnd-7.25.3.json`; the probe takes 2-3 minutes
there and leaves about 20 values it cannot unset (wireless `antenna-mode`,
ethernet `speed`, bridge `admin-mac`). The second is a hAP ax3
(C53UiG+5HPaxD2HPaxD, arm64, `wifi-qcom`, PoE out, an IPQ-PPE switch chip
without a VLAN table) with `container`, `user-manager` and `zerotier`
added, in `devices/` as `c53uig-5hpaxd2hpaxd-7.25.3.json`; it left 21
values (bridge `admin-mac`, ethernet `poe-out`, now left alone, and
`speed`, wifi CAP `certificate`). A dump keeps no MAC address of the router
(`redacted-mac`), an added file no key RouterOS picked (`redacted`). The dump of a real router over the API now and then waits
for an answer that never comes, with no output: stop it and run it again.

Run the acceptance tests on such a router before the probe, which leaves
those values behind (the CAP `certificate` it sets makes the wifi CAP test
fail). They change the router (ether1 in a bridge, VRRP and PPPoE on it,
services, users), so they refuse one that is not a CHR unless
`ROS_HARDWARE` is set and it has the marker `routeros-testenv`: never point
them at a router in use, whose factory address is 192.168.88.1 too. Tests of
what no CHR has run only where `ROS_HARDWARE` lists it (`switch`,
`switch-vlan` for a chip with a VLAN table, `wireless`, `wps-button`,
`routerboard-settings` where the device mode has `routerboard=yes`):

```sh
ROS_HOSTURL=https://192.168.88.1 ROS_INSECURE=true ROS_USERNAME=admin ROS_PASSWORD=... \
ROS_VERSION=7.25.3 ROS_ARCH=arm64 ROS_DEVICE_MODE=container \
ROS_HARDWARE=switch,wps-button,routerboard-settings \
ROS_TEST_CONTAINER_FILE=testenv-busybox-850f8d5ddea5-oci.tar \
ROS_TEST_REST_PORT=443 ROS_TEST_APIS_PORT=8729 \
TF_ACC=1 go test ./routeros -run TestAcc -timeout 150m
```

No `ROS_TEST_API_PORT`: the tests that log in over the plain API (8728:
transport tests, the dynamic row of `/ip/service`) skip where
`ROS_HARDWARE` is set or `ROS_TEST_API_PORT` is not (`testPlainAPI`), and
provisioning turns the plain API off; only a CHR of testenv has it, on
127.0.0.1.
No `ROS_TEST_HTTP_PORT` either: provisioning turns the web server off, and
without it `TestAccSystemCertificateReplaceRevoked` does not check the CRL.

On the hAP ax3 everything passes but what needs a package it does not have
(`wireless`: CAPsMAN v1, wireless access list and security profiles). The
tests of ports and settings put back what they change (ether2, the switch
chip, a switch port, port isolation, the wireless and wifi CAP), key by key
and also when they fail, but not all of a run is undone: after one, reset
the router
(`/system reset-configuration no-defaults=yes`) before the probe or another
run.

The router needs no internet for the container test either:
`provision-hardware` downloads `busybox` on the host for the router's
architecture (`arm64`, or `arm/v7` on a 32-bit ARM router), pinned and
checked by digest as for a CHR (TESTING.md), caches it in
`~/.cache/routeros-chr/containers/` and has the router fetch it as
`testenv-busybox-<digest>-oci.tar` from the host's address on the router's
network (192.168.88.2 next to 192.168.88.1), unless the router has a file
of that name and size already. The router fetches it over plain HTTP from
a port the host opens for that time only, and cannot check a digest:
`provision-hardware` checks its size on the router afterwards, so use it
only on the cable to the test router. The host's firewall has to let the
router connect to that port. Add the `ROS_TEST_CONTAINER_FILE=...` line it
prints to the variables above; without it the container test skips. The
test sets the container's `dns`: a router without internet has no DNS
servers either, and RouterOS does not start a container without one.
`TestAccContainerTest_remoteImage` needs internet on the router and
`ROS_TEST_INTERNET=1`. The image stays in the router's flash (4.4 MB);
remove it when the router is done with tests:
`/file remove [find name~"^testenv-busybox"]`.

```
make testenv-up VERSION=7.25.3 NAME=probe PACKAGES=all DEVICE_MODE=container
make schema-probe NAME=probe   # go run ./tools/schema_changes -list-probe [-f /ip/dns | -menu /ip/dns,/ip/pool]
make testenv-down NAME=probe
```

`DEVICE_MODE=container` lets the probe add container mounts. Some menus
need other items first (`probeSetup` in `probe.go`): a veth and an image
for a container (an image of the probe's own, `probeImage`: an OCI layout of
one text file, which RouterOS imports on any architecture and 7.26 too,
written with `/file add contents=` as `t012a.tar` and `t012b.tar` and
imported with `file=`, never a remote image a router with internet would
pull for each item), a
slave for a bonding, a host for netwatch, a remote target for a logging
action, a VXLAN for its VTEPs. Where the default of a reference is not
shown (`none`, `main`, `default`), the probe adds two items of its own to
point at (`probeExtras`: pools, routing tables, VRFs, IPsec groups and
proposals, hotspot user profiles, DHCPv6 options, certificates with their
keys, interface lists, VXLANs, files, container images and mounts, a ZeroTier instance,
`t012-extra1` and `t012-extra2`) and removes them after the menu. An
argument RouterOS refuses next to another one it cannot unset (`address-pool`
of a mode config, next to `address`) is probed on an item of its own
(`argTargets`).

An argument RouterOS refuses to change after the add (graphing `interface`:
"Can't change interface, please create new config"; a container's
`layer-dir`; SSH keys, which have no set) is marked `fixed`. On an item the
probe added, it is then decided on new items added next to it with the same
arguments and each sample value, removed at once (a container's directories
too): `v1,v2` refused is one value, read back as the values one by one or
an array in scripting a list. An argument that takes a value and reads back
the one before (a container's `root-dir`) is decided the same way, and is
`fixed` too where the new items read back different values: RouterOS takes
it at the add only, and a change applies without effect. So is a
container's `file`, which RouterOS reads back as written, but the container
keeps the image it was added with (`tag`, `effectArgs`). A file renamed
gets another id, as RouterOS makes the id of a file from its name: the
probe finds it again by the new name (`renameArgs`) and marks `name`
`fixed`, as the provider, which changes an item by its id, loses it. The
files the probe changes are its own (`ownItemPaths`). The certificate
the probe changes is signed (`addItem`), and RouterOS refuses any change of
a signed certificate ("read only certificate parameter"), so `fixed` of a
certificate parameter says nothing about an unsigned one. `-types` reports
a `fixed` argument whose attribute has no `ForceNew`: a change in the
configuration fails to apply, applies and shows again on every plan, or
loses the item (a file renamed), instead of replacing it.

`-access` (on a CHR only, never with `-hardware`) also probes the menus the
probe otherwise leaves alone so as not to lose the router: `/ip/service` on
`www-ssl` only (the probe goes over the plain API), a user, a group, a
certificate and an SSH key of its own (`t012-probe*`, removed afterwards),
`/ip/ssh`, and the clock's `date` and `time` (after the build date of
RouterOS, which it refuses to go before; put back to the date and time read
before, a few seconds late). Reboot and the watchdog are left alone always,
and RouterBOARD settings but for three, checked at the end (below). It never changes the `api` service it goes over or the user it logs
in as, and it writes each argument back right after probing it, before the
next one: the service, the SSH settings, a user or a certificate are back
before anything else could cut the session. One it could not write back is
listed at the end, as for every menu.

Where the syntax does not say what an argument takes (`Limit,Netmask`, an
address with a mask, `see documentation`), `samples.txt` gives the values,
from the MikroTik manual (manual.mikrotik.com, CLI reference) and tried on a
test router, as RouterOS reads them back (`2000000`, not `2M`):

```
path argument value [value] [with=arg=value,!arg,...] # source
/ip*/firewall/* tcp-flags syn ack with=protocol=tcp # https://manual.mikrotik.com/...
```

`path` may be a pattern (`/ip*/firewall/*`); a line that names the menu wins
over it. `with=` sets arguments the value needs first (`protocol=tcp` before
`tcp-flags`, `mac-protocol=ip` before a bridge filter's `src-address`), all
in one set, as RouterOS may take them only together (`type=dns` of netwatch
with a DNS name as `host`), and `!arg` unsets one first
(`!ipv6-interface`; an empty value or `none` where the menu has no unset,
as an LTE APN); the probe puts them back afterwards. `%20` is a space. The values are used
for an argument the add of a new item asks for too (`route-distinguisher` of
a BGP VPN). The manual also states a type for each argument (`multi` or
`object` is a list, `super`, `composite` and `alt` one value), a weaker
source than a router.

The probe records more than the verdict, as fields of the same line
(`path argument verdict [field...] [# why]`):

* `json=` the JSON type of the value in `print` with `.json` (API `=.json=`,
  REST `{".json":""}`; RouterOS 7.26 and later, 7.24 and 7.25 answer
  "unknown parameter"): `array` is a list even with one value or none. It is
  read after the first write and from the item as it was, without writing.
  Where the probe has no verdict an array gives one (`list`); where it
  contradicts the probe the router still wins, and `-types -markdown` lists
  it. On 7.24 and 7.25 it is only a hint from 7.26, never a verdict;
* `order=` and `dup=` of a list (verdict `list` or `both`): `b,a` written and
  read back is `kept` (and `a,b` reads back `a,b` too), `sorted`, `other` or
  `refused`; `a,a` is `kept`, `dropped`, `refused` or `other`, with
  RouterOS's answer in `duperr=` when it is refused (the generated tests
  expect that error). Each pair is written after one value alone, so a pair
  RouterOS takes and ignores does not read as sorted. A kept order is
  written once more the other way round over `a,b`: read back as `a,b` it
  is `ignored`, RouterOS keeps the order written but ignores a write that
  only reorders the values (servers of the NTP client); the values
  read back of each alone are the reference, so a value RouterOS writes in
  another form still tells the order;
* `values=` the samples written, `read=` what RouterOS read back of each
  where that differs (`192.0.2.1/32` for `192.0.2.1`, `default-small/
  default-small` for a queue); a space, comma, hash and percent sign are
  written `%20`, `%2C`, `%23`, `%25`;
* `hidden`: taken, but not shown when read back (until another argument is
  set); `ignored`: taken, and read back as before (or another argument
  shows it had no effect, `effectArgs`); `fixed`: refused (or ignored, but
  taken at the add) after the add, the verdict (if any) from new items, or
  taken with another id for the item (`renameArgs`).

The probe also adds new items to every menu of the provider that has items
(not `/container`, which would fetch an image; not `/ip/service`, which
has no add; not users, groups, certificates and SSH keys, which it adds as
items of its own only, with `-access`: `freshSkip`) as a user would: with
nothing but `disabled=yes`, then each argument the error names (`missing
=name=`, `X required`), filled with a sample value. `/console/inspect`
marks no argument as required (checked on 7.26rc2, `child` and `syntax`),
so the errors are the only source. A second item, with the second sample of
each required argument, tells a value RouterOS picks (`bridge1`, a MAC
address, a random port) from its default. Both are removed again. It writes
`added/<version>.txt`: per menu `path * required=a,b [filled=c] [compared]`
(`filled`: set because the error named it in another way, such as `name or
regexp required`, so not proven required; `compared`: two items were
added), or `path * unknown # why`, then `path argument default=v` or
`picked=v`, with `json=` on 7.26, for each value a new item has that nobody
set. On 7.26 a JSON array there is a list verdict too, for arguments the
probe did not write. `late=auth-key@/system/ntp/key` in the
first line is an argument that RouterOS refused with the value of an item of that menu
that the probe had just added, and took within ten seconds. The items of
`needs` need names of their own for it: two with the same one in different menus leave
the argument out.

For every release with a `lists/` file, an attribute only the probe can
decide (a list attribute, or a string the syntax describes as an address, a
prefix, an item, the singular of the argument, or only the first part of a
compound value, which may be a list as well: `gateway` of a DHCP network)
without a verdict there is a `not-probed` finding: a new attribute of that
kind does not pass unseen. A verdict of a real router (`-hardware`) settles
the argument for every release, as a CHR has no radio, LTE or switch chip;
a verdict of a CHR settles it for a real router of the same version, which
the probe set up less (a container, ZeroTier), where the syntax of the
argument is the same on both: where it differs, it may be another argument
on the router. A release whose probe never saw a menu takes the verdict of
another release, where the syntax of the argument is the same on both: "Menu
probe" measures a new menu on the channels of the day only. Where no probe
can have a verdict, `manual_verdicts.txt` gives one from the MikroTik manual,
never taken for a probe's (see "Verdicts from the manual").

### Menus behind a guard

`pathGuards` (`guards.go`) prepare a menu before the probe changes it and put
back what they changed after; a guard that fails leaves the menu unprobed.

* `/system/routerboard/settings`: a real router reads these at boot, and
  they outlive `/system reset-configuration`. The probe writes only
  `boot-protocol`, `cpu-frequency` (values of the board's own completion)
  and `preboot-etherboot-server` (`onlyArgs`), never `boot-device` or
  `protected-routerboot`, which could keep the router from reaching
  RouterOS. It logs the values read before with the console command that
  writes them back, writes each value back right after probing it, as for
  every argument, and at the end reads all three again: if one differs, it
  fails with that command. No scheduler or script goes on the router, and
  the probe never reboots it.
* `/system/leds`: the probe's own LED item needs LEDs no enabled item has
  ("One led can't have multiple assigments!"), two for a list, and every
  LED of the hAP ax3 has a default item. The probe takes LEDs no item has
  first, else disables the items of two (`ledN`, the last first) and enables
  them again after: they keep their ids and `default`.

`argItems` probe an argument on an item of the router's other than the
menu's target, changed and put back the same way:

* `/interface/ethernet power-cycle-ping-address`: only with `-poe-port
  etherN` (with `-hardware`), on that port, which must be a PoE-out port
  that does not ping now, with `power-cycle-ping-enabled=no` set first
  whatever `samples.txt` says: the address is only stored, the port is never
  power-cycled. The port's PoE settings are logged first with the console
  command that writes them back, and read again after the probe: one that
  differs fails with that command. The hAP ax3 has PoE out on ether1 only,
  the hAP ac3 LTE6 none; on ether1 of the hAP ax3 it is `single`.
* `/interface/wireless secondary-frequency`: on the 5 GHz radio (`wlan2` of
  the hAP ac3), the only one with 80+80 MHz channels.

RouterOS has a safe mode over the API as well: `/safe-mode/take`, then
`release`, `unroll` or `print` (CHR 7.25.3). Changes made in it are undone
when the session ends without `release`, as Ctrl+X in the console. The
probe does not use it: it holds about 100 changes, then turns itself off
and keeps the rest, and it does not help after a power cut.

The kinds of problems, with the group of their fix in ADR-0003 (decision 7):
(a) widening, minor release with a state upgrader; (b) a fix that keeps the
type in the state, patch release; (c) a change existing configurations
cannot survive: a major release, with a state upgrader where the type in the
state changes, whose pull request and release notes say what to change in the
configuration (ADR-0003, amended 2027-01-01).

| Kind | Problem | Group |
|---|---|---|
| `bool` | RouterOS takes only yes and no; the attribute is not a bool | c |
| `not-bool` | the attribute is a bool, RouterOS takes other values too | a |
| `int-words` | the attribute is a number, RouterOS also takes words | a |
| `int-time` | the attribute is a number, RouterOS takes a time interval | a |
| `int-other` | the attribute is a number, RouterOS takes other values | a |
| `list` | RouterOS takes a list (syntax or probe), the attribute is one value | c |
| `not-list` | the attribute is a list, the probe saw RouterOS take one value | c |
| `time` | RouterOS takes a time interval; the attribute does not compare times (`TimeEqual`) | b |
| `rejects` | the provider's validation refuses values RouterOS takes | b |
| `not-number` | RouterOS takes only numbers; the provider takes any text | b |
| `enum` | RouterOS takes only keywords; the provider takes any text | b |
| `abbreviation` | the provider takes the start of a keyword, which RouterOS completes | b |
| `set-order` | a set, but RouterOS keeps the order given: a list if the order means something | c |
| `list-sorted` | a list, but RouterOS sorts the values or drops duplicates | c |
| `normalised` | RouterOS reads back another form of the value written, no `DiffSuppressFunc` takes it | b |
| `required` | RouterOS requires the argument to add an item; the attribute is optional | c |
| `not-required` | the attribute is required; RouterOS adds an item without it | b |
| `not-computed` | RouterOS picks a value of its own for a new item; the attribute is not `Computed` | b |
| `not-probed` | only the list probe can tell, and it has no verdict | - |

The last six come from what the probe saw. `set-order` is reported for every
set whose order RouterOS keeps: the tool cannot know whether the order means
something, so `known_types.txt` decides, with `(c)` where it does (DNS
servers of a PPP profile) and `ok:` where it does not (interfaces). `time`
runs the attribute's `DiffSuppressFunc` too: with `1m` on the router, `60s`
and `60` in the configuration must be no change (RouterOS reads a number
without a unit as seconds), and `60s` must be one of `2m` and of `30s`. The
exceptions are the `ok:` lines of `known_types.txt`: the `timeout` of the
address lists, which RouterOS counts down, so a longer time in the
configuration is no change there. `normalised` runs the attribute's
`DiffSuppressFunc` (and that of its elements) with the value read back and
the value written; one that cannot run without a real plan counts as taking
it. `required` is not reported for an attribute with a `Default`, which is
sent anyway, and is in group (c): a configuration that leaves the attribute
out (an imported item, or one RouterOS fills, such as `instance` of a BGP
connection with `AlwaysPresentNotUserProvided`) fails to plan once it is
required; `not-required` is not reported for `name`, which the provider asks
for so that a configuration names what it manages, even where RouterOS would
pick one; `not-computed` is not reported when the `DiffSuppressFunc` hides a
value nobody set (`AlwaysPresentNotUserProvided`). Defaults are not findings
(ADR-0003, decision 8): `-markdown` lists the attributes whose `Default`
differs from what a new item gets, and those that get a value from RouterOS
without being `Computed` or having a `Default`.

`rejects` tries the attribute's validation with the values RouterOS takes:
both ends of each range and every keyword. `-types -markdown` prints all
findings as tables by group (`-f` limits the paths). `known_types.txt` lists
the accepted ones, one `path attribute kind # reason` per line; `rejects`,
`enum` and `abbreviation` name their values (`rejects=v1,v2`, a space as `%20`, a comma as `%2C`), so a value more
or less is a new finding. The reason starts with the group of the kind
(`(b) ...`), with `todo:` for `not-probed` (why the probe cannot tell yet, never `ok:`),
or with `ok:` for a finding that was looked at and is not a problem (the
syntax shows only part of what RouterOS takes); `-markdown` lists those
apart. A line that no longer matches fails the check. The check cannot see
the values a `StringInSlice` takes that RouterOS does not. `-check` warns of
a channel release without a dump.

`abbreviation` is about the start of a keyword (`no` for `none`). RouterOS
completes it and reads the full word back, so every plan would show a change,
and the provider takes only full words (ADR-0005). The check tries every start
of every keyword on the attribute, also in a list, a block and an inline map
(`security.wps`). An attribute whose validation takes one needs

```shell
go run ./tools/schema_changes -keywords
```

which writes the keywords of all dumps into
`routeros/provider_keywords_table.go`; the provider refuses an abbreviation of
those at plan, and no other value. A test fails when the table is not what the
dumps give. A number counts as the start of a word (`9` for `9-SIGKILL`), as
RouterOS reads the word back, unless a dump shows that the attribute takes
numbers or a time next to the words (`true` in the table: `80` is no
abbreviation of `802.2`). Where the dumps show only words and the number is a
value all the same (`0` for the priority of a bridge port), a line in
`known_types.txt` leaves the attribute out. Next to the name of another item the provider cannot tell a short
name from an abbreviation. Where a dump shows such names, the attribute is left
out, and `-keywords` prints it with the names it saw: a keyword among them
(`dhcp`, `bridge`) means that `isTestItem` in `types.go` has to know it. Where
none does, its line in `known_types.txt` says so and names the
keywords (`abbreviation=none # ok: also takes the name of a queue`), and
`-keywords` leaves it out, too. `TestAccKeywordAbbreviations` writes the
abbreviations to a router and fails for an attribute where RouterOS keeps one
as it is, which is a name.

A release without a dump can have a new keyword that is the start of an old one
(`wpa` next to `wpa2-psk`), and the provider refuses it until the table knows
it. `-check` warns of a channel release without a dump, and
`TestAccKeywordAbbreviations`, which CI runs on every supported release, fails
as RouterOS keeps the new word as it is. It tries only the menus it has an item
for; for the others (it logs them as skipped) only a user would notice. Then
make the dump of the release (`make schema-dump`), run `-keywords`, and
release a patch.

Menus that only hardware has (switch chip, PoE, RouterBOARD settings, W60G)
have no syntax dump. For them `docs_types.txt` gives the type from the
MikroTik manual, one `path argument type default url` per line: the type is
a choice separated by `|` of `yes` and `no` (alone, a bool), ranges
(`0..4095`), `time`, `decimal`, `string`, `other` (addresses, names of
items) and keywords, with `list:` before a list; the default is `-` when the
manual gives none; the url is the page of the manual (manual.mikrotik.com). The
manual is a weaker source and often behind RouterOS, so it is used only where no dump
has the argument: a line for an argument a dump has, or that no attribute
takes, fails the check. Findings from the manual link to its page (and
their lines in `known_types.txt` end with `(docs: <url>)`), and
`-markdown` also lists the attributes whose `Default` differs from the
manual's (ADR-0003 rule 8; they do not fail the check).

## Attributes without a verdict

The `not-probed` lines of `known_types.txt`, each with a `todo:` that says
why (a test keeps this list and those lines in step), and the run that
settles each. Every other attribute has a verdict of a probe or, below, of the
manual.

* A probe of a real router, whose interfaces have other names in the syntax. A
  CHR takes a list for `/ipv6/dhcp-relay dhcp_server`, `/interface/wifi/network labels` and
  `/interface/wifi/network/radio labels`, and one value for each of the
  others: `/interface/wifi/network security_owe_transition_interface`, `/ipv6/dhcp-relay interface`, `/routing/ospf/static-neighbor address`,
  `/interface/bridge/nat in_interface`,
  `/interface/bridge/nat out_interface`, `/ipv6/firewall/raw in_bridge_port`,
  `/ipv6/firewall/raw in_interface`, `/ipv6/firewall/raw out_bridge_port`,
  `/ipv6/firewall/raw out_interface`, `/ipv6/nd/proxy interface`, `/interface/eoipv6 remote_address`,
  `/interface/macsec interface`, `/ipv6/neighbor interface`, `/tool/traffic-monitor interface`,
  `/routing/rip/static-neighbor address`, `/routing/pimsm/bsr/candidate address`, `/routing/pimsm/bsr/rp-candidate address`,
  `/mpls/interface interface`, `/mpls/ldp/interface interface`, `/mpls/ldp/neighbor transport`,
  `/mpls/ldp/remote-mapping nexthop`, `/mpls/traffic-eng/interface interface`
  and `/routing/igmp-proxy/mfc upstream_interface`. A CHR takes a list for
  `/interface/bridge/mdb interface`, `/routing/gmp interfaces`, `/routing/igmp-proxy/mfc downstream_interfaces`,
  `/routing/isis/interface-template interfaces`, `/routing/pimsm/interface-template interfaces`,
  `/routing/pimsm/igmp-interface-template interfaces` and `/routing/rip/interface-template interfaces`, too.
* A probe of 7.26, which takes a longer `/interface/macsec cak`.
* A probe of a router with a Wi-Fi radio: `/interface/wifi mld_interface`. A hAP ax3 takes one value and refuses two, also
  without a Wi-Fi 7 radio, and the manual has one interface.
* None: `/interface/wifi/network/radio channel_frequency`. Only 7.26rc2 has no verdict, which has other limits
  in the syntax; a CHR with 7.24.8, 7.25.3 and 7.26rc4 takes a list.
* A probe of an arm64 router and of 7.26rc2 with xfrm interfaces: `/ip/ipsec/policy/group interface`. A CHR with
  7.25.3 and 7.26rc4 takes one value.
* A probe of an arm64 router and of 7.26rc2: `/interface/wifi/provisioning supported_hw_caps`. A CHR with 7.24.8,
  7.25.3 and 7.26rc4 takes a list.
* A probe that writes several words at once: `/interface/macsec/profile ciphers`, which the manual has as `multi`,
  and the test of the resource writes with two.
* None: `/ip/ipsec/key/psk key`, as its menu has no `set`.
* None yet: `/ip/dhcp-server/alert interface`. The probe writes only bridges of
  its own there, one at a time. Nor for `/tool/sms port`, where it writes only `none`: another
  port can be the console of the router or a modem.
* A probe of real routers, as above, for `/ip/media interface`. A CHR takes one value.
* A probe of 7.26rc2: `/system/package/update vrf` and `/tr069-client vrf`. A CHR with 7.26rc4 takes one value.
* A list probe with two values. The tests of the resources write one: `/disk file_path`, `/disk iscsi_address`,
  `/disk media_interface`, `/disk nfs_address`, `/disk nvme_tcp_address`, `/disk smb_address`,
  `/iot/mqtt/brokers certificate`, `/ip/media/settings thumbnails` and `/system/watchdog send_smtp_server`.
* None: `/system/watchdog watch_address`. The probe may write only `none` and the addresses of the router itself
  there, as the router restarts when another one does not answer.

### Verdicts from the manual

`manual_verdicts.txt` gives a verdict, `list` or `single`, for an attribute
no test router can probe, with the manual's page and section it rests on
(`manual: https://manual.mikrotik.com/...`). It is not a probe's verdict:
`-types` takes it only where no probe has one, and reports the line once a
probe has one (the router wins). The same test keeps this list and that
file in step:

* `/interface/lte nr_band`: `list`. The `interface/lte` page gives
  `nr-band multi { array-id, nr-band: enum }`, as `band multi { array-id,
  band: enum }`, which the hAP ac3 probes as a list, and both have the same
  syntax shape (the value's name aside) in the CHR and hAP ax3 dumps; the hAP
  ac3's lists its modem's bands for `band` only. No test router has a 5G
  modem; the LTE modem of the
  hAP ac3 takes `nr-band` but never shows it.
* `/interface/wireless secondary_frequency`: `list`. The `interface/wireless`
  page gives `secondary-frequency multi { array-id, secondary-channel: enum
  (auto) }`, and every dump (7.24.8 to 7.26rc2, CHR and hAP ac3) has the
  syntax `SecondaryChannel[,SecondaryFrequency]`, a channel being `auto` or
  a number. The hAP ac3 parses `5775,5795` and `auto,5795`, refusing them
  only as it refuses `5775` alone ("secondary channel not allowed": its
  radio has no 80+80 MHz `channel-width`), while `5775,abc` fails on the
  element ("input does not match any value of secondary-channel"). No test
  router has an 80+80 MHz radio that stores one.

## Acceptance tests of lists

`-list-tests` writes `routeros/list_order_gen_test.go` from the probe files
(ADR-0005, decision 5), for the attributes listed in `listTests` of
`listtests.go`, each with the lines its resource needs. Each test applies
the two sample values, then the other way round, then one of them twice,
plans again after each apply (`PlanOnly`, the plan must be empty), and
reads the attribute from the router: for a `TypeList` in the order of the
configuration, as the probe read it back, for a `TypeSet` in any order.
Where RouterOS refuses a duplicate the step expects the error; where it
drops one from a list, a plan that is not empty (`list-sorted`). The tests
run over the API and REST like the rest of the suite. A unit test fails
when the file no longer matches the probe files, and the generator refuses
an attribute whose releases disagree, as one test runs on all of them:

```
go run ./tools/schema_changes -list-tests
make testacc NAME=... RUN=TestAccListOrder
```
