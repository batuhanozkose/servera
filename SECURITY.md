# Security policy

Servera runs on your servers with access to your apps, databases, backups and domains, so we take
reports seriously and fix them first.

## Reporting a vulnerability

**Please do not open a public issue.** Report privately through GitHub:
**Security → Report a vulnerability** on this repository (a private security advisory).

Include what you found, how to reproduce it, the version (`servera version` or the dashboard's
Settings → Updates) and the impact you see. We will acknowledge within three working days, keep
you informed, and credit you in the advisory unless you prefer not to be named.

## Supported versions

Security fixes go into the latest release. Until 1.0, upgrading to the latest release
([Upgrading](docs/guides/upgrading.md)) is how fixes are applied.

## Scope

In scope: the control plane, the agent, the CLI and its MCP server, the installer and upgrade
scripts, the images Servera builds, and isolation between projects and environments on a server.
The [security model](docs/architecture/security.md) describes what Servera protects and how.

Out of scope: the security of the apps you deploy, findings that need root on the server, and
denial of service by a user who already has admin rights on the installation.
