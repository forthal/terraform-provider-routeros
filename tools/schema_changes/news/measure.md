The published schema has names and most types. What `add` refuses to go without, whether an argument takes a list, and what
clears it are only on a router. Measure before you write anything:

1. Start the workflow "Menu probe" with the command of the task (it needs the right to start workflows; otherwise ask for the run), or
   use a test router: `make testenv-up VERSION=<new release> NAME=probe PACKAGES=all`, then `make schema-dump NAME=probe`,
   `go run ./tools/schema_changes -menu-dump <new release>` and `make schema-probe NAME=probe MENU=<menu>`.
2. Put the files of its artifacts into `tools/schema_changes/` (`syntax/`, `menus/`, `lists/`, `added/`, `cleared/`, `addresses/`, `reads/`), and read
   the differences before you commit them.
3. Is the dump in `syntax/` one of a release that had none? Then it also needs a file in `unset/`, and its name in `syntaxOrder` in
   `tools/schema_changes/generate.go`: without that the generator does not read it.

4. Did the probe try, and RouterOS refused its values (the task says what the files have)? It will do so again. Find two whole values that a router takes, and add them to
   `tools/schema_changes/samples.txt`, which holds only values that were tried on a router.

The workflow measures the newest release of long-term, stable and testing. Hardware that a CHR lacks:
`tools/schema_changes/README.md`, "Menus behind a guard" and the part about `-hardware`.
