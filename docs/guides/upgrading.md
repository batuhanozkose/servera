# Upgrading Servera

Servera releases are versioned container images (`ghcr.io/tayfunerbilen/servera-server` and
`servera-agent`, `linux/amd64` and `linux/arm64`, signed with cosign) built by the release workflow
for every `v*` tag ([ADR 0015](../adr/0015-releases-and-upgrades.md)). Any earlier release upgrades
directly to the newest one ([ADR 0021](../adr/0021-upgrade-compatibility.md)).

## Is there a new version?

**Settings → Updates** shows the installed version, the newest release with its notes, and the
command to run; the Settings tab shows a dot when a newer release exists. The control plane asks
GitHub every 6 hours (a plain request that reveals only that an installation of your version
exists). Turn it off with `SERVERA_UPDATE_CHECK=off` in `/opt/servera/.env`.

On the server:

```bash
sudo /opt/servera/upgrade.sh --check
```

## Upgrade the control-plane server

```bash
sudo /opt/servera/upgrade.sh
```

upgrades to the newest release (`--version v0.4.0` for a specific one). What happens:

1. the images of the new version are pulled (the script stops if they are not available);
2. the new version's stack definition and upgrade script are taken from its image; when that
   script differs from the installed one, it takes over, so each release upgrades itself;
3. Servera's own database is backed up to
   `/var/lib/servera/upgrade-backups/<time>-before-upgrade.dump` and the backup is checked, and
   the current stack files are kept beside it; the last 10 upgrades are kept;
4. the new stack files are installed, the exact version is pinned in `/opt/servera/.env` and the
   stack restarts. **Apps keep serving**: only the control plane and the agent restart. When a
   release changes the edge (Caddy) itself, the script says so first: the edge restarts and public
   requests are refused for about a second;
5. the script waits up to 3 minutes for the control plane to report the new version and for the
   agent to reconnect;
6. if that fails, it restores the database from the backup, puts the previous stack files and
   images back, starts them, and exits with an error explaining what happened.

Dashboard changes made while a failed upgrade was in progress are lost in the rollback; app data is
never touched by upgrades. The dashboard and API are unavailable for the few seconds the control
plane restarts, so upgrade when no deploy is running.

Running the installer again (`install.sh --version …`) does the same.

**From the 0.1.0 release candidates**, run the installer again instead of `upgrade.sh`: their
upgrade script cannot take over the new stack definition.

## Upgrade worker nodes

On each additional node, after the control plane:

```bash
sudo /opt/servera/upgrade.sh --agent-only
```

The agent and the node's stack definition are switched; the agent must reconnect within 3 minutes,
otherwise the previous ones come back. Agents of the previous version keep working with the new
control plane, so nodes can be upgraded one at a time.

## Private images

While the repository is private, its images are private too. Create a GitHub token with only the
`read:packages` permission and log in once on every server:

```bash
echo <token> | sudo docker login ghcr.io -u <github-user> --password-stdin
```

(or pass `--registry-user` and `--registry-token` to the installer). The update notice needs the
repository to be public; until then Settings → Updates says the last check failed.

## Verifying images

```bash
cosign verify ghcr.io/tayfunerbilen/servera-agent:v0.4.0 \
  --certificate-identity-regexp 'https://github.com/tayfunerbilen/servera/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The installer does this automatically when `cosign` is installed.

## Making a release

1. **Migrations**: CI runs `scripts/check-migrations.sh`, which refuses a migration that would break
   the previous release (dropping or renaming a column, changing its type, making it `NOT NULL`)
   unless it is marked `-- servera:contract <reason>`. Split such a change over two releases:
   add and write both (expand), drop the old one a release later (contract).
2. **Upgrade paths**: run `scripts/upgrade-path-test.sh --from <tag>` for every earlier final
   release. It installs that release on a fresh VM with its own installer, deploys an app, upgrades
   while requesting the app every 200 ms, checks the data, starts the earlier release on the new
   schema, tests the hand-over to a newer upgrade script, an edge restart, and a rollback.
3. **Release notes**: rename `## Unreleased` in `CHANGELOG.md` to the version and date, with
   **Upgrade notes** when anyone has to do something. A final release without its section is
   refused; the section becomes the GitHub release notes and the text in Settings → Updates.
4. Tag and push:

```bash
git tag -a v0.4.0 -m "Servera v0.4.0" && git push origin v0.4.0
```

Tags with a suffix (`v0.4.0-rc.1`) become pre-releases and do not move `latest`.

## Testing

- `scripts/upgrade-test.sh` runs against the dev stack: a good upgrade keeps data and writes the
  backup; an upgrade to a version that deletes data and crashes is rolled back and the data is
  restored.
- `scripts/upgrade-path-test.sh` is the full path test above, on a VM (Lima).
- `scripts/vm-install-test.sh` installs on a fresh VM, upgrades and reboots.
