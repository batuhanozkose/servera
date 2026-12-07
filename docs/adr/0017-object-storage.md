# 0017. Object storage: S3-compatible buckets on Garage

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Railway offers private S3-compatible buckets as a project item, with one bucket and one set of
credentials per environment, exposed as variables (`BUCKET`, `ACCESS_KEY_ID`, `SECRET_ACCESS_KEY`,
`REGION`, `ENDPOINT`). Apps moving to Servera need the same: uploads, user files, backups of their
own, static assets.

The usual self-hosted choice, MinIO, is no longer an option: its community edition lost its
console in 2025, stopped shipping binaries and images, and its repository was archived in 2026 with
published security advisories left unfixed. The candidates that remain:

| | License | Footprint | Fit |
|---|---|---|---|
| **Garage** (Deuxfleurs) | AGPL-3.0 | one small Rust binary, runs on a few hundred MB | built for self-hosted, geo-distributed clusters of small nodes; admin API v2 for buckets, keys, quotas and layout; actively developed and funded (NLnet) |
| SeaweedFS | Apache-2.0 | several components (master, volume, filer, S3 gateway) | strong at very large file counts; more to operate |
| RustFS | Apache-2.0 | single binary, MinIO-like | young; API and durability record still forming |
| Ceph RGW | LGPL | heavy | far beyond one to a few servers |

## Decision

- **Garage runs as a system component** (`servera-storage`, image `dxflrs/garage`, pinned) on the
  control-plane node, next to the database. It is a separate process from an unmodified upstream
  image, so its AGPL license does not extend to Servera.
- **A bucket is a service of kind `bucket`** on the canvas. It has no container: deploying it in an
  environment creates (or keeps) that environment's Garage bucket and an access key limited to it,
  through Garage's admin API. Everything services already have works for buckets: environments,
  references (`${{Bucket.ACCESS_KEY_ID}}`), deletion, the audit log, the CLI and MCP tools.
- **Railway's variables:** `BUCKET`, `ACCESS_KEY_ID`, `SECRET_ACCESS_KEY`, `REGION`, `ENDPOINT`,
  plus `SERVERA_BUCKET_NAME` / `RAILWAY_BUCKET_NAME`. They are provided variables of the bucket
  service, computed per environment from the stored credentials (the secret is encrypted like other
  secrets), so a new environment never inherits another environment's credentials.
- **Endpoint:** `https://s3.<apps domain>` through the edge, path-style URLs (one certificate, no
  wildcard). Like Railway, buckets are reached over the public endpoint; access needs the key.
  Between the edge and Garage sits a small gateway in the control plane: S3 clients sign
  `Content-Length: 0` on bodiless requests (DeleteObject), and Go's HTTP client, which the edge
  uses, never sends that header for DELETE, so Garage would reject every such request. The gateway
  writes those requests with the header when their signature covers it.
- **Single node:** `replication_factor = 1`, the `sqlite` metadata engine (LMDB can corrupt after an
  unclean shutdown and is not portable between architectures) and automatic metadata snapshots
  every 6 hours. Data lives in `/var/lib/servera/storage`.
- **Deleting** a bucket service (or its environment) revokes its keys at once; the data is removed
  after 48 hours, so a mistaken delete can still be recovered by an operator.

## Alternatives considered

- **A Garage container per bucket (as a template, like databases):** simple isolation, but one
  process, port and certificate per bucket, and no path to multi-node replication.
- **Pointing users at an external S3 provider:** works today with variables, but is exactly the
  dependency on another provider the project exists to remove.

## Consequences

- One Garage instance serves every project; isolation is per access key, enforced by Garage.
- Bucket data is on one disk until Garage runs on several nodes with `replication_factor = 3`
  (planned with multi-node storage). Until then the protection is an **hourly off-site copy**:
  new and changed objects, encrypted to the backup key, with an encrypted manifest so a bucket
  restores from the copy alone; deleted objects stay in the copy for 30 days.
- Garage upgrades are deliberate, tested changes (pinned image), like Railpack.
