# 0029. Pinned images, image updates and the version catalog

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

A service that runs an image names it by a tag: `mysql:9.7`, `valkey/valkey-bundle:9-alpine`,
`mongo:8`, `myorg/api:latest`. A tag moves: the publisher points it at each new patch release (and
`mongo:8` or `valkey-bundle:9` at each new minor). Servera pulled an image only when the node did not
have it, so:

- **Security fixes never arrived.** A database stayed on the patch release its node first pulled,
  however many came after, and nothing said so.
- **Nodes disagreed.** Two replicas, or a database moved to another node, ran whatever the tag meant
  on the day each node pulled it: a move could change the version without anyone asking.
- **Nothing said a release was ending.** MySQL 8.4, PostgreSQL 16 and every other series has an end
  of support; a database on one gave no warning, and nobody had to notice when PostgreSQL 19 came
  out.

An open-source project also needs this to stay true without its first authors: which series are
offered and until when must live in one file that anyone can update, checked by a machine.

## Decision

1. **A deployment runs one exact image.** When a deployment of an image source is built, the node
   pulls the tag and reports the digest it got, and the deployment records `tag@digest`
   (`mysql:9.7@sha256:…`). Everything that runs for that deployment uses it: its replicas on every
   node, restarts, moves to another node, cron runs, the pre-deploy command, the checks of
   [ADR 0027](0027-database-images.md), restore drills. A tag that already names a digest is used as
   it is.
2. **When the newest image is taken.**
   - A **database** keeps the digest it runs; only an **image update** (below) or a new version
     moves it.
   - An **app** takes the newest image for its tag whenever a person or a push deploys it (as
     `:latest` users expect).
   - **Redeploy, rollback and the automatic restore** of a failed database deploy run the exact image
     of the deployment they repeat.
   - An agent too old to report digests deploys the tag as before.
3. **Updates are found, shown and applied by a person.** Every six hours the control plane asks
   each registry what the tags in use point to now: one `HEAD` of the manifest per tag, anonymous,
   which counts against no pull limit. A tag that moved is an **image update** for each service that
   runs it, with the new release's version read from the image's configuration (`MYSQL_VERSION`,
   `PG_VERSION`, `VALKEY_VERSION`, `MONGO_VERSION`, the OCI version label). The dashboard shows it;
   **Update** deploys it as a deployment of its own (trigger `image-update`), so a database goes
   through ADR 0027's checks and, for MySQL and MariaDB, a backup first. Nothing is applied by
   itself: a database restart is the person's choice.
4. **The version catalog.** `internal/catalog/catalog.json` is the one place that says, per engine:
   - the series Servera offers (`offered`), the first being the default for new databases;
   - each series' end of support and latest patch release (`cycles`), as
     [endoflife.date](https://endoflife.date) publishes them.

   The templates, the versions the dashboard and the CLI offer, and the upgrade paths read it. The
   dashboard shows a database's end of support next to its version, warns six months ahead, and says
   plainly when it has passed.
5. **A bot keeps it current.** A weekly workflow runs `go run ./scripts/catalog-update`, which reads
   endoflife.date and rewrites the cycles. When anything changed, it opens a pull request listing the
   changes and any new series not yet offered (PostgreSQL 19, a new MySQL LTS). Offering a new series
   stays a person's change: it needs its image, its upgrade path and its tests. The catalog ships
   inside each release, so an installation never calls endoflife.date itself.
6. **Except Servera's own images on an installation built from source** (2026-12-10). There every
   server builds the Postgres images (ADR 0027) itself, in no registry, and Docker gives each build
   a digest of its own: a pin made on one server names an image no other server has, and a standby
   or a move fails. Those images run by their tag, which holds Servera's version, so every server
   runs the build of the same commit, once every server is rebuilt from it. The agent never pulls an
   image of the `servera/` namespace (apps' builds, the stack and Postgres built from source): it is
   Docker Hub's, where a stranger holding that account could publish one; such an image is built or
   copied to a server, or it is missing. They get no update checks either. A release's images are in
   a registry and are pinned like any other.

## Alternatives considered

- **Pull the tag on every deploy, for databases too:** simple, but a variable change would then
  upgrade a database without anyone choosing it, and replicas would still disagree after a move.
- **Apply patch releases automatically:** patch releases are meant to be safe, but a database
  restart at a moment no one chose is not. Automatic updates can come later as a per-service
  setting, on top of the same detection.
- **Watch the registries from the nodes:** every node would ask; the control plane asks once per tag.
- **Renovate or Dependabot for the catalog:** they track dependencies in manifests, not support
  windows of the databases an installation offers; a small purpose-built check is easier to read
  and to change.
- **Fetch the catalog at run time:** an installation would depend on, and report to, an outside
  service; shipping it with the release keeps self-hosting self-contained.

## Consequences

- Deployments record `tag@digest`; the dashboard shows the tag with a short digest.
- An image a registry deletes can no longer be pulled by its digest. A move to a node that does not
  have it then fails visibly instead of silently running another version; Update moves it to the
  tag's current image.
- Private registries still need credentials Servera does not handle yet; their tags are pinned the
  same way, and their updates are not found.
- The weekly workflow needs Actions to be allowed to open pull requests in the repository settings.
