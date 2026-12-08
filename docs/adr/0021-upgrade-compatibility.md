# 0021. Upgrade compatibility rules

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

[ADR 0015](0015-releases-and-upgrades.md) made upgrades safe for one step: back up the control-plane
database, switch images, roll back by restoring the backup when the new version does not become
healthy. Once Servera is open source, people will upgrade from whatever version they installed,
months later, with apps that must keep serving. Four gaps remained:

1. `upgrade.sh` switched images but kept the old stack definition (`compose.yaml`) and its own old
   logic; only re-running the installer refreshed them. A release that changed the stack was not
   fully applied by the documented command.
2. Nothing stopped a migration from breaking the previous version (dropping or renaming a column),
   so a rollback had to restore the database and lose what changed meanwhile, and a control plane
   and agents of neighbouring versions could disagree.
3. Only the step from the immediately previous version was tested, and only with the same code.
4. People had to know a version number to upgrade, and had no way to learn a new one existed.

## Decision

1. **Expand, then contract.** Every release's schema works with the previous release's code. A
   breaking change is split over two releases: add the new column or table and write both (expand);
   once a release no longer reads the old one, drop it (contract). `scripts/check-migrations.sh`
   (CI) fails on a migration newer than the last release that drops or renames a table or column,
   changes a column's type, makes a column `NOT NULL`, or adds a `NOT NULL` column without a
   default, unless the file says `-- servera:contract <why the previous release no longer uses it>`;
   and on any change to a migration that is part of a release.
2. **The target version runs the upgrade.** `upgrade.sh` takes the stack definition and the upgrade
   script from the new agent image. If the new script differs, it hands over to it, so a release can
   change how it is upgraded. The current stack files are kept with the database backup and restored
   on rollback.
3. **Latest by default, always pinned.** Without `--version`, `upgrade.sh` resolves the newest final
   release (the version label of the registry's `latest` image) and pins that exact version in
   `.env`. `--check` only reports the installed and the newest version.
4. **Supported paths:** any earlier release upgrades directly to the newest. The control plane is
   upgraded first; agents of the previous version keep working with it (the agent protocol only
   gains fields), so nodes follow one at a time. `scripts/upgrade-path-test.sh` builds an earlier
   release from its tag, installs it on a fresh VM with its own installer, fills it with data and a
   running app, upgrades to the current code while probing the app, then checks the data, and that
   the earlier release still starts on the new schema. It needs a VM, so it runs before every
   release (from each earlier final release) rather than on every push.
5. **Apps keep serving.** An upgrade restarts the control plane and agents, never app containers
   (the agent's workload hash must not change between versions; when it must, the change is rolled
   out as a zero-downtime redeploy). The edge restarts only when its own definition changes, and
   `upgrade.sh` says so beforehand: requests are refused for about a second. The path test fails if
   the app misses a request while the edge is unchanged.
6. **Update notice.** The control plane asks GitHub for the newest release every 6 hours (a plain
   GET with `User-Agent: Servera/<version>`; nothing else is sent) and the dashboard shows it, with
   its notes and the command. `SERVERA_UPDATE_CHECK=off` turns it off.
7. **Release notes** come from `CHANGELOG.md`: each version's section, with an "Upgrade notes" part
   when something needs attention. The release workflow refuses a final release without one.

Rollback still restores the pre-upgrade backup: the failed version may have written data the old one
does not expect. Rule 1 is what makes neighbouring versions work together and keeps restoring rare
and harmless; restoring without a backup is possible later on top of it.

## Alternatives considered

- **Down-migrations:** each would need its own tested inverse, and none can bring back data a
  migration dropped. Expand/contract avoids needing them.
- **A `servera upgrade` command or an Upgrade button driven by the control plane:** the control plane
  would restart itself mid-upgrade and could not roll itself back. The host script stays in charge;
  the dashboard shows the command. [ADR 0022](0022-one-click-upgrades.md) adds a button that only
  starts the same script in a separate container, which avoids this.
- **Polling the container registry for new versions:** the registry has no release notes; GitHub
  releases have both.

## Consequences

- Removing a column takes two releases. Reviewers check the `-- servera:contract` reason.
- Upgrades apply stack changes, including new services and a new edge, without re-running the
  installer.
- The update check reveals to GitHub that an installation of a given version exists; it can be
  turned off.
- The path test grows with every release; past about 20 releases it will test the last 20 and every
  `.0` release.
