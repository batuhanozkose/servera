# Upgrading Servera

Servera releases are versioned container images (`ghcr.io/tayfunerbilen/servera-server` and
`servera-agent`, `linux/amd64` and `linux/arm64`, signed with cosign) built by the release workflow
for every `v*` tag ([ADR 0015](../adr/0015-releases-and-upgrades.md)).

## Upgrade the control-plane server

```bash
sudo /opt/servera/upgrade.sh --version v0.4.0
```

or run the installer again with `--version v0.4.0`. What happens:

1. the images for `v0.4.0` are pulled (the script stops if they are not available);
2. Servera's own database is backed up to `/var/lib/servera/upgrade-backups/<time>-before-upgrade.dump`
   and the backup is checked; the last 10 are kept;
3. the images in `/opt/servera/.env` are switched and the stack restarts. Running apps keep serving:
   only the control plane, agent and edge restart;
4. the script waits up to 3 minutes for the control plane to report `v0.4.0` and for the agent to
   reconnect;
5. if that fails, it restores the database from the backup, starts the previous images again and
   exits with an error explaining what happened.

Dashboard changes made while a failed upgrade was in progress are lost in the rollback; app data is
never touched by upgrades.

## Upgrade worker nodes

On each additional node, after the control plane:

```bash
sudo /opt/servera/upgrade.sh --agent-only --version v0.4.0
```

The agent is switched and must reconnect within 3 minutes, otherwise the previous agent image comes
back. Agents and the control plane of neighbouring versions work together, so nodes can be upgraded
one at a time.

## Private images

While the repository is private, its images are private too. Create a GitHub token with only the
`read:packages` permission and log in once on every server:

```bash
echo <token> | sudo docker login ghcr.io -u <github-user> --password-stdin
```

(or pass `--registry-user` and `--registry-token` to the installer).

## Verifying images

```bash
cosign verify ghcr.io/tayfunerbilen/servera-agent:v0.4.0 \
  --certificate-identity-regexp 'https://github.com/tayfunerbilen/servera/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The installer does this automatically when `cosign` is installed.

## Making a release

```bash
git tag -a v0.4.0 -m "Servera v0.4.0" && git push origin v0.4.0
```

Tags with a suffix (`v0.4.0-rc.1`) become pre-releases and do not move `latest`.

## Testing

`scripts/upgrade-test.sh` runs against the dev stack: a good upgrade keeps data and writes the
backup; an upgrade to a version that deletes data and crashes is rolled back and the data is
restored.
