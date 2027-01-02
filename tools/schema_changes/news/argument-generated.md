The Go file is written by the generator: change only the own part (`tools/schema_changes/README.md`, "The own part").

1. Is the argument in a dump of `syntax/`? If not, recipe "measure" comes first.
2. The command `-generate <resource>` names the gaps: give the attribute a `description` under `attributes`, and answer what the generator asks
   (`list`, `order`, `removal`, `careful`, two values for the test).
3. Does the router let in, let through or accept more once the line is gone? A person says so ("For a person"): then it goes into `protectiveAttributes` or `protectiveFalses` in
   `routeros/provider_protective_attributes.go`, and otherwise into `harmless` of the own part, with the reason. The generator asks only where it has a hint.
4. The first release with the attribute, its type, its check and its unset come from the dumps. Do not write them by hand.
5. Does nobody need it? Then it goes into `left_out` with the reason, and the next report shows that.
6. `make generate`, and read the difference of the Go file: only the new attribute and its test may be there.
