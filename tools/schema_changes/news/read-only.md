A field that only reading shows needs an attribute, or each read warns that it is not in the schema (`TESTING.md`, "Fields missing from the schema").

- It is useful in a configuration (an address, a state to check): a `Computed` attribute with the type that RouterOS shows, and a check in the test that
  it is read. In an own part: `attributes: {<name>: {read_only: <type>, description: ...}}`.
- It is a counter, or changes by itself: `PropSkipFields` in a resource by hand, `skipped` with the reason in an own part.
- RouterOS shows a secret in it: `Sensitive`, and the tables for secrets.
