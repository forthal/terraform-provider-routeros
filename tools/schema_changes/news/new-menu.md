A new resource is made by the generator, never by hand (`adr/0007`, `tools/schema_changes/README.md`, "A new menu" and "The own part").

1. Measure the menu: recipe "measure".
2. Write the first own part with the first `-generate` command of the task, and answer every `TODO` in it. The second one names the gaps that
   are left. An answer about secrets, names, order or values that are not safe comes from the list "For a person".
3. Does the probe not manage to add an item? Write an own part with only `menu` and `setup`, and probe again.
4. `make generate` writes the Go file, its test, the example and the tables. Do not edit what it writes.
5. What a unit test still asks for by hand: a secret (`secretItems` or `secretsNotRead`, and `log_mask.go`), a name that only sounds like
   one (`notSecret`), and the line of the menu in the files of `unset/` where RouterOS offers an unset.
6. A menu that only the new release has: say "RouterOS 7.x and later" in the description.

Not worth a resource? Then add a line with the reason to `tools/schema_changes/news/not_ours.txt`, and nothing else.
