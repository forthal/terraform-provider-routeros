The provider already sends this, so a user of the new release meets it first. Do this task before the others.

1. Which releases still have the old name or value? Long-term and stable are supported, and must keep working. Look with
   `go run ./tools/schema_changes -check long-term,stable,testing,development`.
2. Then one of these (`AGENTS.md`, "Changing the provider"; `adr/0003`, decisions 5 to 7):
   - **Another name for the same thing** (look for a new argument in the same menu): a line under the release in
     `routeros/mikrotik_resource_drift.yaml`. The attribute keeps its name.
   - **Another form of the value**: a conversion in `routeros/mikrotik_compatibility.go`, with a unit test for the old and the new release.
   - **Gone, and a supported release still has it**: keep the attribute, and do not send it to a release that lacks it: `mikrotik_compatibility.go`.
     Say in the description up to which release it works.
   - **Gone from every supported release**: `Deprecated` now, in `removedFields`, and removed in a later major release.
   - **New words**: add them to the check of the attribute, and name the first release that has them in the description. The router refuses them on an older one.
   - **Words that are gone**: keep them while a supported release takes them.
3. A change that needs another configuration is a breaking one: `BREAKING CHANGE:` in the commit, and a yes of a person before that.
4. Not true on a router (only the schema says so)? Then a line with the reason in `known.txt` or `known_types.txt`.
