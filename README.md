# Servera

**An open-source, self-hostable platform for deploying apps, databases and domains with
a Railway-like experience, on a server you control.**

> Status: first working version, local development only. Not ready for production use yet.

## Why

Usage-based PaaS pricing is great until it isn't. Our own bill kept multiplying as we added
projects, although most of it paid for memory held by idle containers and for traffic. The same
workload fits on one dedicated server for a flat monthly price; Servera brings back the
convenience that a raw server takes away.

Servera aims to keep the experience (push to deploy, one-click databases, domains with
automatic TLS, variables, logs, a clean dashboard) and drop the per-minute meter.

## How you will use it

- **Self-hosted:** install Servera on your own Ubuntu servers and own everything. Start with
  one server, add more nodes as you grow.
- **No data loss by design:** replicated and backed-up databases and volumes, tested restores.
- **Move from Railway:** import projects with their services, variables, domains and data.
- **Agent-ready:** a CLI, a public API and an MCP server so AI agents can deploy and operate projects.

## Documentation

- [Roadmap](docs/ROADMAP.md)
- [Architecture overview](docs/architecture/overview.md)
- [Security model](docs/architecture/security.md)
- [Experience design](docs/design/experience.md)
- [The Servera mark](docs/brand.md)
- [Local development](docs/guides/local-development.md)
- [Import a project from Railway](docs/guides/import-from-railway.md)
- [Installation](docs/guides/installation.md)
- [A production server on Hetzner](docs/guides/hetzner.md)
- [Domains: DNS records and certificates](docs/guides/domains.md)
- [Disks and RAID](docs/guides/disks.md)
- [Upgrading Servera](docs/guides/upgrading.md)
- [Connecting GitHub](docs/guides/github.md)
- [Builds: Railpack and Dockerfile](docs/guides/builds.md)
- [Languages: Node, Python, Go, PHP, Ruby, Java, Rust, static](docs/guides/languages.md)
- [Buckets: S3-compatible object storage](docs/guides/buckets.md)
- [TCP proxies](docs/guides/tcp-proxy.md)
- [HTTP logs and request metrics](docs/guides/http-logs.md)
- [Alerts: notification channels, webhooks and monitors](docs/guides/alerts.md)
- [Rotating a database password](docs/guides/database-passwords.md)
- [Config as code](docs/guides/config-as-code.md)
- [The servera CLI](docs/guides/cli.md)
- [API tokens](docs/guides/api-tokens.md)
- [The MCP server for AI agents](docs/guides/mcp.md)
- [Running on several servers](docs/guides/multi-node.md)
- [Backups and point-in-time recovery](docs/guides/backups.md)
- [Disaster recovery](docs/guides/disaster-recovery.md)
- Research
  - [Competitive landscape](docs/research/competitive-landscape.md)
  - [Component evaluation](docs/research/component-evaluation.md)
  - [Railway feature map](docs/research/railway-feature-map.md)
  - [Railway CLI and MCP parity](docs/research/railway-cli-mcp-parity.md)
- [Architecture decision records](docs/adr/README.md)
- Tools
  - [`railway-audit`](tools/railway-audit/README.md): see where your Railway bill goes

## Quick start (local)

```bash
make dev   # needs Docker, Go and Node.js
```

Then open http://servera.localhost. See [local development](docs/guides/local-development.md).

## License

To be decided before the first public release ([ADR 0010](docs/adr/0010-license.md)).
