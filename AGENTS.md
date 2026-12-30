# AGENTS.md

`mog` is a Go CLI and stdio MCP server for Outlook mail, calendar, contacts, To Do and OneDrive over Microsoft Graph. Build, test and lint targets are in the `Makefile`; CI is `.github/workflows/ci.yml`.

## Invariants

Tests in `internal/graphapi/security_invariants_test.go` and `internal/cmd/mcp_server_test.go` enforce these. When one fails, change the code to satisfy it; change the test only when the user asks for the rule itself to change.

- Every `*Client` method that writes calls `ensureWritable()` first, or `ensureMaySend()` when it can send mail or invites. This is the single enforcement point for `--no-write` and `--no-send` across CLI, MCP and scripts.
- Mailbox-scoped methods build paths with `userPath(target, ...)`, so `--mailbox` reaches `/users/{target}`; a hard-coded `/me` silently acts on the caller's own mailbox.
- Result fields carrying text written by someone else (subjects, bodies, names, locations) are tagged `untrusted:"true"`, which `--wrap-untrusted` and MCP rely on.
- A continuation link from Graph is followed only after `validateGraphContinuation`, because the request carries the bearer token.
- MCP exposes only `curatedTools`, read tools by default. Each write sits in the narrowest tier (`--allow-write`, `--allow-send`, `--allow-destructive`).
- Results go to stdout in the selected format; hints, prompts and progress go to stderr.

## Running a built binary

`make build` writes `bin/mog` in the `mog-dev` storage namespace: its own config directory and Keychain items, so it needs its own `./bin/mog auth login`. On macOS every new binary triggers a Keychain access prompt on its first token read, and the command waits until a human clicks **Always Allow**. Ask the user to approve it rather than debugging the hang. Run live checks with `--no-send` (or `--no-write`) unless the user asks otherwise.

## Workflow

- Branch from `main`, open a PR, and merge only after both CI jobs (`test`, `lint`) pass. Squash-merge and delete the branch.
- Conventional Commits. When adapting someone else's patch, keep them as a `Co-authored-by:` trailer.
- Pushing a `vX.Y.Z` tag runs `release.yml`, which publishes the GitHub release and the `dreamorosi/homebrew-tap` cask. When GitHub cancels the macOS job because no runner picked it up, re-run the failed job.
- This is a fork of [rlrghb/olkcli](https://github.com/rlrghb/olkcli). `internal/graphapi` no longer uses the Graph SDK, so upstream changes there are ported by hand onto `rest.go`, keeping the upstream author.
