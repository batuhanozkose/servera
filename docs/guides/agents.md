# AI agents

Most work on Servera can be done by an AI coding agent: Claude Code, Cursor, VS Code, Codex,
Gemini CLI, Windsurf or any agent that runs commands and starts MCP servers. The agent uses the
`servera` CLI's MCP server ([MCP guide](mcp.md)) with the rights of whoever signs it in, so
everything it does is what that person could do, and shows in the dashboard like their own changes.

The dashboard's **Agents** page has everything below, filled in with your installation's address.

## The fastest way: one prompt

Paste this into your agent, with your installation's address (the Agents page fills it in):

```text
Set up Servera for this project and deploy it:
1. Install the Servera CLI: curl -fsSL https://servera.example.com/cli/install.sh | sh
2. Sign in with `servera login https://servera.example.com`. It shows a code; tell me, and I approve it in the browser.
3. Add its MCP server for yourself: `servera mcp install` (or `--agent <yours>`), then reload your tools.
4. With the servera tools, create a project, add the databases this code uses (Postgres, MySQL, Redis…), set its variables from theirs, deploy this directory, give it a domain, and tell me the URL.
Ask me before deleting anything.
```

The agent installs the CLI, starts the sign-in and waits for you to approve it in the dashboard
(the sign-in code is typed there, never carried by a link), registers the MCP server, and does the rest.

## By hand

```bash
curl -fsSL https://servera.example.com/cli/install.sh | sh   # the CLI matching this installation
servera login https://servera.example.com                     # approve the code in the dashboard
servera mcp install                                           # Claude Code; or --agent <name>
```

`/cli/install.sh` is served by your installation with its version filled in. It downloads that
release of the CLI from GitHub and refuses it unless its SHA-256 matches the release's
checksums. `SERVERA_CLI_DIR` chooses where it goes (default `/usr/local/bin` when writable, else
`~/.local/bin`).

| Agent | Command | Writes |
| --- | --- | --- |
| Claude Code | `servera mcp install` (`--project` for `.mcp.json`) | through `claude mcp add` |
| Cursor | `servera mcp install --agent cursor` | `~/.cursor/mcp.json` (`--project`: `.cursor/mcp.json`) |
| VS Code | `servera mcp install --agent vscode --project` | `.vscode/mcp.json` |
| Codex | `servera mcp install --agent codex` | `~/.codex/config.toml` (`--project`: `.codex/config.toml`) |
| Gemini CLI | `servera mcp install --agent gemini` | `~/.gemini/settings.json` (`--project`: `.gemini/settings.json`) |
| Windsurf | `servera mcp install --agent windsurf` | `~/.codeium/windsurf/mcp_config.json` |
| Any other | add a stdio server | `{ "mcpServers": { "servera": { "command": "servera", "args": ["mcp"] } } }` |

## Agents without a browser

CI jobs, servers and cloud agents cannot approve a sign-in. Give them a token instead, scoped to
the projects they need, with the least role that does the job and an expiry
([API tokens](api-tokens.md)):

```bash
export SERVERA_URL=https://servera.example.com
export SERVERA_TOKEN=srv_…
```

The MCP server and every CLI command read these variables.

## In the repository

An agent that finds these files knows how the project is deployed, and so does the next one:

- **`servera.ts`**: the services, databases, variables and domains ([config as code](config-as-code.md)).
  `servera config generate` writes it from what runs now; `servera config apply` applies changes.
- **`AGENTS.md`**: a note for agents, for example:

  ```markdown
  ## Deploying
  This project runs on Servera (https://servera.example.com). Use the servera MCP tools or the CLI:
  - `servera up` deploys this directory; `servera logs` and `servera status` show how it runs.
  - Infrastructure is in servera.ts: change it there, then `servera config apply`.
  - Never print or commit secrets; variables hold them.
  ```

## Limits

- An agent has at most the rights of the person or token it signs in with. A restricted token
  cannot create projects, import from Railway, manage tokens or change installation settings.
- Tools that delete are marked destructive so agents ask first, and deleting a project,
  environment or service also needs its name typed again.
- Revoking the token (Settings → API tokens, or the Agents page's **Manage and revoke**) stops
  the agent at once.
