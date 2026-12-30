# mog

`mog` is a scriptable CLI and stdio MCP server for Outlook mail, calendar,
contacts, To Do and OneDrive, over Microsoft Graph. It works with personal
Outlook.com accounts and work or school Microsoft 365 accounts. It is a fork of
[olkcli](https://github.com/rlrghb/olkcli).

## Install

```bash
brew install dreamorosi/tap/mog
# or
go install github.com/dreamorosi/mog/cmd/mog@latest
```

On macOS, tokens are stored in the Keychain. After each upgrade, the first command
asks for Keychain access: choose **Always Allow** and it won't ask again until
the next upgrade.

## Use

```bash
mog auth login                 # add --enterprise on a work account for rules, automatic replies and directory search
mog mail list --json --results-only
mog --help                     # every command; mog <command> --help for its flags
```

To give an agent access, register `mog mcp` as a stdio MCP server. It exposes read tools only until you opt
tools in with `--allow-write`, `--allow-send` or `--allow-destructive`.

For unattended runs, `--no-write`, `--no-send` and `--no-input` (or `MOG_NO_WRITE`,
`MOG_NO_SEND`, `MOG_NO_INPUT`) refuse writes, sends and prompts for every
command, including those reached through MCP.

## Credential store

| Variable | Effect |
| --- | --- |
| `MOG_KEYRING_BACKEND` | `auto` (default), `keychain`, `secret-service`, `kwallet`, `pass` or `file`. `auto` falls back to `file` with a warning; a named store fails instead. |
| `MOG_KEYRING_PASSWORD` | Passphrase for the `file` store, for headless use. |
| `MOG_CONFIG_DIR` | Overrides the config directory. |

## License

See [LICENSE](LICENSE). To report a vulnerability, see [SECURITY.md](SECURITY.md).
