# 0012. CLI and MCP server mirror Railway's

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Servera replaces Railway for our own projects. People, scripts, CI jobs and AI agents already
know the `railway` CLI and Railway's MCP server. Command names, flags and tool names are a public
interface: once scripts and agent prompts depend on them, renaming is expensive. We need to decide
what shape that interface takes before anyone depends on it.

The CLI also needs things the HTTP API did not have: a login flow that works from a terminal,
deploying a local directory without Git, interactive shells inside containers, and database shells
that need nothing installed locally.

## Decision

1. **One binary, `servera`, with Railway's command names and flags.** Where Railway has a command,
   Servera's has the same name, aliases and flags (`up -d -c -m --json`, `logs -b -n -f -S -U`,
   `variable set --stdin --skip-deploys`, `ssh -- cmd`, `connect`, `run`, …). Where Servera has a
   capability Railway's CLI lacks (backups, nodes, PITR restore), it gets its own command in the
   same style. The mapping and the gaps are kept in
   [the parity matrix](../research/railway-cli-mcp-parity.md).
2. **`servera mcp` is a local stdio MCP server inside the same binary**, built on the official Go
   SDK (`github.com/modelcontextprotocol/go-sdk`). Tool names match Railway's MCP tools
   (`list-projects`, `describe-environment`, `get-logs`, `set-variables`, `generate-domain`,
   `restore-database-to-time`, …). Tools resolve targets like the CLI: explicit ids/names win,
   otherwise the link of the working directory. Destructive tools are annotated as such.
3. **Both are clients of the public REST API with an API token.** No private endpoints: what the
   CLI can do, a script can do with `servera api`.
4. **Login is a device flow.** `servera login` asks the server for a device code, opens
   `/cli-login?code=…` in the dashboard, where a signed-in user approves it; the CLI then receives
   an API token once. Codes expire after 10 minutes and are single-use. `--token` and the
   `SERVERA_URL` / `SERVERA_TOKEN` environment variables cover CI.
5. **Local directories deploy through uploads.** `servera up` packs the directory as a gzip tar
   (exactly the files Git would track, or a `.serveraignore`/`.gitignore`-filtered walk), uploads it
   with its SHA-256, and the server keeps it in its data directory for 14 days. The agent downloads
   it with its node token, verifies the checksum and builds it like a Git checkout.
6. **Interactive sessions go over WebSocket through the control plane to the agent**, which runs
   `docker exec` (with or without a TTY) in the workload. Nothing is exposed on the nodes, the
   control plane checks permissions and writes an audit entry for every session, and database
   shells run the engine's client inside its own container.

## Alternatives considered

- **Our own command design.** Cleaner in places, but every Railway habit, script and agent prompt
  would break. Compatibility wins; we deviate only where Railway's semantics do not apply.
- **Wrapping or forking the Railway CLI.** It is tied to Railway's GraphQL API and account model.
- **A hosted (HTTP) MCP endpoint on the control plane.** Useful later for remote agents; a local
  stdio server needs no new attack surface and reuses the CLI's login and directory links.
- **SSH into nodes for `ssh`/`connect`.** Needs keys on every node and a reachable SSH port, and
  bypasses the control plane's RBAC and audit log.
- **Pushing local code to a Git remote for `up`.** Forces a repository on users; uploads work for
  any directory and keep Git optional.

## Consequences

- New Railway CLI/MCP features become candidates for Servera; the parity matrix is reviewed when we
  update it, and anything we cannot offer is listed there with the reason.
- Uploads occupy disk on the control plane (bounded to 1 GiB each, pruned after 14 days); the server
  needs a persistent data directory (`/var/lib/servera-server`, a volume in both compose files).
- API tokens created by the CLI are long-lived like other API tokens; `servera logout` revokes them,
  and scoped tokens ([API tokens](../guides/api-tokens.md)) limit what CI and agents can do.
- `servera ssh` and the MCP `exec-command` give shell access to containers to every member of a
  project. That matches the dashboard's permissions model (members can deploy arbitrary code anyway)
  and every session is audited.
