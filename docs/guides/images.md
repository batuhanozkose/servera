# Images: pinned, updated by you

A service that runs a Docker image (an app such as `ghcr.io/acme/api:latest`, or a database such as
`mysql:9.7`) names it by a tag, and a tag moves: its publisher points it at each new release. Servera
makes sure every service runs one exact image until you choose another, and tells you when a newer
one is out ([ADR 0029](../adr/0029-pinned-images-and-version-catalog.md)).

## One exact image per deployment

When a deployment of an image starts, the node pulls the tag and Servera records the image's
digest: the deployment log says `Using image mysql:9.7, now sha256:b0007ee20ed1`, and the service's
image setting says which digest it runs. Everything of that deployment runs exactly that image:
its replicas on every server, restarts, a move to another server, its cron runs and pre-deploy
command, restore drills.

When a new deployment takes the newest image of the tag:

| Deployment | App | Database |
| --- | --- | --- |
| Deploy (a person, the CLI, an agent, a push) | the newest | the one it runs |
| Redeploy or rollback of an earlier deployment | that deployment's image | that deployment's image |
| **Update** (below) | the newest | the newest, checked first |

A database never changes release because a variable changed or a server was added: only an update,
or a new version you choose, moves it. An image whose tag already names a digest
(`mysql:9.7@sha256:…`) runs that digest.

## Updates

Every six hours Servera asks each registry what the tags in use point to now: one request per tag,
anonymous, that counts against no pull limit. A tag that moved shows up:

- in the service's **Settings → Image** (a database's **Settings → Database → Image**): "A newer
  image of mysql:9.7 is available: 9.7.4 → 9.7.5", with **Update**;
- for a **database**, also as an amber "needs attention" item on its card, as it usually carries
  security fixes.

**Update** deploys the newest image. A database restarts on it after the checks of the
[databases guide](databases.md) (an image that cannot open the data is refused with the database left
running; MySQL and MariaDB are backed up first). Nothing is updated by itself: you choose when a
database restarts. If the image's tag in Settings names a digest, Update moves it to the new one.

The release versions come from the image itself (`PG_VERSION`, `MYSQL_VERSION`, `VALKEY_VERSION`,
`MONGO_VERSION`, or the `org.opencontainers.image.version` label); an image that says none is shown
by its digest.

## What to know

- **Private registries:** Servera does not send registry credentials yet, so private images are
  pinned like any other but their updates are not found.
- **A deleted image:** a registry that deletes an old image makes its digest impossible to pull. A
  move to a server that does not have it then fails with that error, instead of quietly running
  another version: **Update** moves the service to the tag's current image.
- **Images in no registry** (built on the server, or loaded from an offline bundle with
  `install.sh --images`) run as the server has them: when the pull fails and the image is there,
  the deployment uses it and says so in its log.
- **Older agents** (before this release) deploy the tag as before, without a digest, until their
  server is upgraded.
