The provider already sends this, so a user of the new release meets it first. Do this task before the others.

1. Is it done already? Look for the name in `routeros/mikrotik_compatibility.go` and in `tools/schema_changes/known.txt`: the report sees neither, and names the
   field until every release that it compares lacks it.
2. Which supported releases, long-term and stable, still have the old name or value? They must keep working. The first commands of the task tell: when their
   report has this task, too, that release has it. ("is not after" means that the new release is on that channel itself.)
3. **Does it protect something?** Without a matcher a firewall rule is for more traffic, and without a check of a certificate or a password the router or its
   clients accept more. So does a limit that holds somebody to an amount (`limit_bytes_in`); one that is there for the speed of a port can go either way, so give both sides to the person. Then a field that is left out in silence is a weaker configuration that looks like the strong one. The list "For a
   person" has the question for each field. Without an answer, or with a yes, the field is never left out: see "Gone, and it protects".
4. Then one of these (`AGENTS.md`, "Changing the provider"; `adr/0003`, decisions 5 to 8):
   - **Another name for the same thing** in the same menu (the task lists what is new there): a line under the release in
     `routeros/mikrotik_resource_drift.yaml`. The attribute keeps its name. For a field that protects, check on a router that the new one means the same.
   - **Another place**: the same thing is in another menu now. Give the resource of that menu the attribute first (a task of its own), and then name it in the
     description, and in the error if the plan refuses the old one. Where the provider cannot set the new place, say so and name the one of RouterOS. The
     names alone are no proof: the manual or a router has to say that it is the same.
   - **Another form of the value**: a conversion in `routeros/mikrotik_compatibility.go`, with a unit test for the old and the new release. Never to a
     value that protects less.
   - **Gone, and it protects**: the plan refuses it on a release that lacks it, with a `CustomizeDiff` of the resource. `minVersionDiff` in
     `routeros/mikrotik_min_version.go` is the model, for the way round: an unknown version is left to RouterOS, and the error says what to change and ends with
     `destroyRefused`. But refuse each value of the configuration, also one that the plan keeps: after an upgrade the router has dropped it, and the state may not show that.
     The user takes the line out with open eyes, or puts something else in its place. The error and the description say what. With `ignore_changes` Terraform puts
     the value of the state into the configuration, so the plan is still refused once the line is gone: the error names that, too. A value that means the same as no field (`unlimited`) may pass,
     and then it is not sent. Is the refusal a breaking change? Not while only a testing release lacks the field, which is not supported; ask a person all the same.
   - **Gone, it protects nothing, and a supported release still has it**: keep the attribute, and do not send it to a release that lacks it: in
     `compatWriteFields`, behind `routerOSVersionAtLeast` with the release of the task (a candidate of 7.26 counts as 7.26). Say in the description up to which release it works.
   - **Gone from every supported release**: `Deprecated` now, in `removedFields`, and removed in a later major release. One that protects is refused
     in the plan first, as above.
   - **New words**: add them to the check of the attribute, and name the first release that has them in the description. The router refuses them on an older one.
   - **Words that are gone**: keep them while a supported release takes them.
5. **Test** on the fake router, with real Terraform (`newTerraformCLI`, `planFails`; `TestRemovedLineAfterDowngrade` is a model): the last release with the field and the
   first without it, a new resource on each, and a router that is upgraded while the line is there. There an update of another field must not send the old one,
   and with a refusal nothing is written. The fake router takes any field, so look at what was sent. The acceptance tests of the task may not touch the field at all.
6. A change that needs another configuration is a breaking one: `BREAKING CHANGE:` in the commit, and a yes of a person before that.
7. Not true on a router (only the schema says so)? Then a line with the reason in `known.txt` or `known_types.txt`.
