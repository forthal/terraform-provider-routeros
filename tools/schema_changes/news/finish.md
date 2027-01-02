1. Run the commands of the task that are left. The acceptance tests (`make testacc`) need a router: `make testenv-up VERSION=<new release>`, and the same on
   stable, or `make ci-test RUN=<tests>` for all releases in CI. Without either, say in the pull request that they did not run.
2. `go test` names what is missing in a table, with the file. Believe it over this report. `make lint` compares with `origin/main`: in a copy without it, `make lint LINT_BASE=main`.
   `make schema-check` checks the types with the newest dump in `syntax/`, which can be older than the release of this report.
3. Commit as `AGENTS.md`, "Commits and branches", says: `feat(<resource>): ...` for something new, `fix(<resource>): ...` for a correction.
4. Then make this report again (`make routeros-news RELEASE=<old>:<new>`): the change stands under "The provider has it already", and the task is gone.
