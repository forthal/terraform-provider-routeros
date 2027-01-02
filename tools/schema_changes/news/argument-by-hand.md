The Go file is written by hand. (`make own-part RESOURCE=<resource>` can move the resource to the generator. That is a task of its own.)

1. **The value.** Know what it looks like before you write a check, a comparison or a test: two whole values, and how the router shows them. The
   report has names and types, and not what the argument means: look in the manual of MikroTik, and say where a value comes from. "Only the first part of
   the value" means that the definition, with its length, is not the one of the whole value: no check from it. A length counts bytes, and
   a byte is two hexadecimal digits.
2. **Schema.** Add the attribute `Optional`, with the type of the task and a check only where the type is certain. The helpers are in `AGENTS.md`,
   "Helpers"; for a key in hexadecimal digits there is `sameHexDigits` (`HexEqual` is for numbers). Its description ends with "RouterOS 7.x+.", with the release
   of the task (7.26 also for 7.26rc4). Is the name not the one of the argument with `-` and `.` as `_`? Then it goes into `MetaTransformSet`.
3. **First release.** Add the attribute to `minVersionAttributes` in `routeros/mikrotik_min_version.go` with that release.
   `TestMinVersionTable` compares it with the dumps in `syntax/`.
4. **Taking the line out.** Exactly one of these. Neighbors in the file may have an older habit: do not copy it.
   - **RouterOS offers an unset** (the task says so): the argument goes into `unsettableFields` in `routeros/mikrotik_unset_fields.go`, and with a value into
     the line of the menu in `routeros/mikrotik_unset_fields_menus_test.go`. The removal has to show in the plan, so neither `AlwaysPresentNotUserProvided` nor
     `NotUserProvidedOr(compare)` nor `Computed` may be on the attribute: they hide it, and the unset is never sent. Only a plain comparison is right.
     An offer is no proof that the unset clears the value: `cleared/` or a router tells.
   - **It does not, and a value clears it**: that value goes into `clearingWays` in `routeros/mikrotik_clearing_rules.go`, and the argument into the line of the menu in
     `routeros/mikrotik_clear_fields_menus_test.go`. Measure the value (the files in `cleared/` have it). A value that nobody has measured
     goes into `assumedWays` instead, with where it comes from. The same holds: nothing may hide the removal.
   - **Nothing clears it, or the router always shows a value of its own**: `AlwaysPresentNotUserProvided`, or `NotUserProvidedOr(compare)`, so that a configuration
     without the line plans nothing. The description says that the router keeps the value.
5. **What it protects** (`adr/0003`, decision 8). Does the router let in, let through or accept more once the line is gone? A person says so ("For a person"), and then the
   attribute goes into `protectiveAttributes` in `routeros/provider_protective_attributes.go`, or into `protectiveFalses` when its `false` is what protects. In a menu of
   `noMatchers` each new attribute counts as a matcher, so there only one that is none needs an entry. It protects nothing: say why in the pull request, and in `harmlessHere`
   or `neverProtects` where a test asks. **No test finds a missing entry here**: one only knows the names that protect in another menu.
6. **A secret** is `Sensitive`, in `secretItems` (or `secretsNotRead`, with the reason), and its name in `log_mask.go`.
7. **Test.** Steps that set the attribute, change it, write it in another form that means the same (no change in the plan), and take it out. Put them into a test that
   the command of the task runs. They run only on releases that have it: copy how another attribute with a first release does it (`testCheckMinVersion`, `SkipFunc`).
   Without a router the same steps run against `testFakeRouter`, with the release in `version`: also check there that an older release refuses the attribute in the plan.
8. **Test values.** Does the task name a file in `test_values/data/`? Add a line for the argument with two values, and run the `-convert` command. `TestConvert` fails without it.
9. **No verdict of a probe?** Then `make schema-check` stops with "not-probed". Measure it (recipe "measure"). Only if you cannot: a line in `known_types.txt` with `todo:` and
   the reason, and one in `tools/schema_changes/README.md`, "Attributes without a verdict". Say in the pull request that the format was never tried on a router.
