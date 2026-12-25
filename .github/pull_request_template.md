<!--
Title: a conventional commit, for example "fix(ip_pool): keep the comment on update".
The rules are in CONTRIBUTING.md and AGENTS.md. No passwords, keys or whole exports of a router, please.
-->

# Description

<!--
What changes for users, and why. Breaking changes first, with what to change in a configuration.
Name the issue it closes. If it fixes something that has an upstream issue or pull request, write "upstream #123".
-->

# Tests

<!-- What you ran and on which RouterOS versions, and what is not tested. -->

- [ ] `go test ./routeros` and `make lint` pass
- [ ] A test fails without this change, or the description says why there is none
- [ ] `make docs` was run after a change of a schema, `templates/` or `examples/`
- [ ] Tested on RouterOS (version, transport):
