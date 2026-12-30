# Security Policy

Only the latest release receives security fixes.

## Reporting a vulnerability

Do not open a public issue. Report it privately at
https://github.com/dreamorosi/mog/security/advisories with steps to reproduce,
the affected versions and the impact.

## Scope

In scope:

- Token or credential leakage
- Authentication bypass or privilege escalation, including a write, send or
  destructive action that `--no-write`, `--no-send` or the MCP tool tiers
  should have refused
- Injection (OData, KQL, terminal escapes, path traversal)
- File system access outside the directories the user allowed
- Supply-chain issues in direct dependencies

Out of scope:

- Denial of service against the user's own CLI process
- Issues in Microsoft Graph itself
- Social engineering
