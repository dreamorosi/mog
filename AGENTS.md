# Repository Guidelines

## Project Structure

- `cmd/mog/`: CLI entrypoint — minimal, delegates to `internal/cmd.Execute()`.
- `internal/cmd/`: Command implementations using kong structs. Each command group has its own file(s): `mail_*.go`, `calendar*.go`, `todo.go`, `todo_checklist.go`, `todo_attachments.go`, `todo_links.go`, `whoami.go`, etc.
- `internal/msauth/`: Microsoft OAuth2 implementation — device code flow, authorization-code + PKCE browser flow (loopback listener), token refresh, credential bridge.
- `internal/graphapi/`: Microsoft Graph API wrapper — mail, calendar, contacts, todo (tasks, checklist items, attachments, linked resources), availability, mailbox settings, mail rules, people. Includes the `targetUser` helper that routes reads to `/me` or `/users/{id}` for delegated mailbox access, and error-shaping helpers (`graphErrorMessage`, `enterpriseError`, `scopeUpgradeError`) in `validate.go`.
- `internal/config/`: Configuration paths via `os.UserConfigDir` (`~/.config/mog/` on Linux, `~/Library/Application Support/mog/` on macOS, `%AppData%\mog\` on Windows).
- `internal/secrets/`: OS keyring integration via `99designs/keyring`.
- `internal/outfmt/`: Output formatting — JSON envelope, aligned tables, TSV, timezone conversion via `ConvertTime()`.
- `SKILL.md`: [Agent Skills](https://agentskills.io) standard file — teaches AI assistants (Claude Code, etc.) how to use `mog` commands.
- `docs/`: user-facing guides — `enterprise-setup.md` walks tenant admins through creating an Entra app registration for `--browser`.
- `contrib/`: helper scripts — `create-entra-app.sh` automates the Entra app registration, admin consent, and assignment via the `az` CLI.
- `bin/`: build outputs (gitignored).

## Build, Test, and Development Commands

- `make build`: build `bin/mog` with version ldflags and the `mog-dev` storage namespace (its own config directory and keychain entries; sign in once with `./bin/mog auth login`).
- `make test`: run tests with race detector.
- `make lint`: run `golangci-lint`.
- `make sign`: sign `bin/mog` with `MOG_CODESIGN_IDENTITY` so the Keychain grant survives rebuilds (macOS; see `docs/development.md`).
- `make install`: build with the release namespace, `mog`, into `$(go env GOPATH)/bin`.
- `make clean`: remove `bin/`.
- `make version`: print current version/commit/date.

## Coding Style & Naming Conventions

- Formatting: `gofmt` + `goimports` with local prefix `github.com/dreamorosi/mog` (configured in `.golangci.yml`).
- Output: keep stdout parseable (`--json` / `--plain`); send human hints/progress to stderr.
- Graph API pointer types: always nil-check before dereferencing (`if x.GetFoo() != nil`).
- Kong commands: one struct per command, `Run(ctx *RunContext) error` method.
- File naming: `mail_list.go`, `mail_get.go` etc. for individual subcommands; `mail.go` for the parent struct.

## Testing Guidelines

- Unit tests: stdlib `testing` package. Test files go next to the code they test (`*_test.go`).
- Existing coverage: `internal/outfmt` (formatting + untrusted-wrapping), `internal/config`, `internal/msauth/scopes`, `internal/graphapi` (validation, capability guards, provider metadata/body contracts, pagination, and security invariants), and `internal/cmd` (paging filters + mailbox-target validation, MCP server/registry, schema generation, argv building, output capture). Coverage is partial — many command and Graph-wrapper paths remain untested.
- Integration tests require a valid OAuth token + live Graph access — run manually, not in CI.
- **macOS validation:** `./bin/mog` stores tokens under the `mog-dev` namespace, so it never reads or rewrites the Keychain items of an installed `mog`. Each `make build` still produces a fresh (ad-hoc) binary identity, so the first token-reading run after a rebuild can raise a macOS Keychain prompt for the `mog-dev` items — a human must click **"Always Allow"**. An automated/agent run can't dismiss the dialog, so a hang on the first post-build command is expected (not a code bug); surface it for manual approval. `make build sign` with the same certificate each time keeps that grant across rebuilds.
- New tests should run cleanly under `go test -race -count=1 ./...` and pass `golangci-lint run`.

## CI

- `.github/workflows/ci.yml` runs on every pull request and push to `main`.
- The `test` job runs `go mod tidy` drift check → `go vet ./...` → `go build ./...` → `go test -race -count=1 ./...` on Ubuntu using the Go version pinned in `go.mod`.
- The `lint` job runs `golangci-lint` v2.11.4 against `.golangci.yml`.
- Both jobs use pinned action SHAs to match `release.yml` style.

## Release & Distribution

- A `vX.Y.Z` tag triggers `release.yml`, which runs goreleaser to attach the binary archives and `checksums.txt` to a GitHub release and update the `mog` cask in `dreamorosi/homebrew-tap` (via the `HOMEBREW_TAP_TOKEN` secret, with a quarantine-strip postflight). There is no npm package, MCP Registry listing, or skill marketplace listing.

## Key Design Decisions

- **Raw OAuth2**: Uses `net/http` directly against Microsoft's OAuth2 endpoints (no MSAL dependency). Refresh tokens stored in OS keyring.
- **Graph REST client**: `internal/graphapi/rest.go` calls Graph over plain `net/http` instead of `msgraph-sdk-go`, which made the binary about 120 MB and builds take minutes. Results are decoded from Graph's JSON into unexported wire types, then mapped onto the exported result types.
- **Embedded Client ID**: `51e726d0-22a4-45f7-a71c-b472ff84c027`. Overridable via `--client-id` / `MOG_CLIENT_ID`.
- **Tenant `common`**: Default tenant accepts both personal and enterprise accounts.
- **Lazy client init**: `RunContext.GraphClient()` initializes on first call — auth commands don't need a Graph client.
- **Delegated mailbox routing**: read paths in `internal/graphapi/{mail,calendar,contacts}.go` take a `target string` first parameter and build their path with `userPath(target, ...)`. Empty target preserves `/me` behavior; a non-empty value hits `/users/{target}/…`. The CLI exposes this as the global `--mailbox` flag (env `MOG_MAILBOX`), validated once via `resolveMailboxTarget` in `internal/cmd/paging.go`. New read and write methods should follow the same shape. Every mailbox-scoped command takes a target: mail, folders, drafts, calendar, contacts, To Do, inbox rules, categories and automatic replies. A method that reads or writes mailbox data through a hard-coded `/me` path is a defect, because with `--mailbox` set it acts on the signed-in user's own mailbox and reports success. Three commands are deliberately unaware, since each answers from the signed-in user's own vantage point: `people search`, `calendar availability` and `calendar find-times`. Failures against another mailbox are wrapped by `sharedMailboxItemError`, usually through `mailboxError`, with the grant hint for that family; a hint names a scope only where Microsoft documents one. `mailboxAwareTools` in `internal/cmd/mcp_server.go` records which tools honour the flag and is checked against the command sources by a test; under MCP, a launch `--mailbox` withholds the tools that cannot honour it.
- **Provider-parity output**: calendar JSON supports opt-in provider body formats (`--body-format text|html`) and additive identity, lifecycle, attendee-response, recurrence, and transaction metadata. Mail and contact list/get/delta outputs include provider synchronization IDs and timestamps when Graph returns them. These fields are additive; concise human-readable output remains stable.
- **Calendar mutation controls**: `calendar create --transaction-id ID --no-reminder` exposes Graph-native idempotency and reminder control. `calendar update --location none --all-day|--timed --no-reminder` distinguishes clearing from omission and validates all-day times in UTC before sending.
- **MCP server**: `mog mcp` (`internal/cmd/mcp*.go`) exposes a curated, read-first allowlist of tools over stdio — not the whole CLI. Tool calls reparse argv and run in-process with stdout captured. Read-only by default; `--allow-write <tool>` exposes a named curated safe-write tool (per-tool opt-in). No HTTP transport (deliberate scope choice). To expose a command, add it to `curatedTools` (read or non-destructive write only).
- **Capability guards**: `--no-write`/`--no-send` enforced once at the `graphapi.Client` layer so the guarantee covers CLI, MCP, and scripts; command allow/deny lists (`--enable-commands[-exact]`, `--disable-commands`) gate dispatch via `commandAllowed()`. `--wrap-untrusted` (forced on under MCP) wraps `untrusted:"true"`-tagged fields for prompt-injection defense.

## Commit & Pull Request Guidelines

- Follow Conventional Commits (e.g. `feat(mail): add --attach flag to send`).
- Group related changes; avoid bundling unrelated refactors.
- PRs should summarize scope, note testing performed, and mention user-facing changes.
- Attribution: when adapting or reworking someone else's PR/patch, keep them as a `Co-Authored-By:` trailer on the commit even if the code was substantially rewritten.

### Review vs. Land

- **Review mode is read-only.** Inspect with `gh pr view <n>` / `gh pr diff <n>`; don't push to a contributor's branch while reviewing.
- **Land mode**: never commit directly to `main` — branch, open a PR, and **wait for both CI jobs (`test`, `lint`) to pass** before merging. Merge with **squash** and delete the branch when it belongs to this repository. Do not delete or attempt to delete branches in contributors' forks; leave those to their owners. Sync `main` and prune afterward.
- Verify behavior before landing user-facing changes (run the binary / a live smoke test), not just unit tests.

## Security & Configuration

- Never commit OAuth tokens or client secrets.
- Prefer OS keychain backends; the file fallback is for headless environments only. `MOG_KEYRING_BACKEND` (`internal/secrets/backend.go`) selects the store: `auto` (default) falls back to the file backend with a stderr warning, any named backend fails instead of falling back. Set `MOG_KEYRING_PASSWORD` for non-interactive file-backend access; an empty passphrase is rejected.
- Config dir (`os.UserConfigDir()` + `/mog` — `~/.config/mog/` on Linux, `~/Library/Application Support/mog/` on macOS) uses 0700 permissions; token files use 0600.
- Device code flow uses PKCE (RFC 7636) — `code_challenge` sent with device code request, `code_verifier` sent during token polling.
- Browser flow (`--browser`) uses authorization-code + PKCE with a `state` CSRF token; the redirect URI is `http://localhost:{port}` (port-ignored matching is documented for localhost only), the listener binds both loopback families (`127.0.0.1` required, `::1` best-effort) on a dynamic port, validates `state` before accepting any result, and serves generic HTML pages that never echo server-provided strings.
- Token refresh is serialized per-email via `sync.Map` of mutexes in `internal/msauth/auth.go` to prevent race conditions.
- KQL search queries are always wrapped in double quotes (Graph `$search` parameter requirement). Property restrictions (`from:`, `subject:`, etc.) and boolean operators work inside the quotes. Literal double-quote characters and backslashes in user input are escaped before wrapping to preserve the query. See `internal/graphapi/mail.go`.
- See `SECURITY.md` for vulnerability disclosure policy.
