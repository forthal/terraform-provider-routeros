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

`known.txt` holds three kinds of exceptions: settings that exist only on
RouterBOARD hardware (switch chip, RouterBOARD settings), which no CHR schema
has (`path *` covers every attribute of a path); attributes the provider sends
under another name (`mikrotik_compatibility.go`); and arguments of a command
other than add and set. Anything else is a provider bug: fix it instead.

Compare two releases, for the provider's resources only:

```
go run ./tools/schema_changes -r long-term:stable -markdown
```

* `-r` - versions or channels to compare (`-r 7.24.8:7.25.3`)
* `-f` - resource path filter (`-f /routing/bgp/connection`)
* `-all` - output all changed resources, not just those present in the provider
* `-markdown` - output in Markdown format for copying to GitHub
