# Buckets (S3-compatible object storage)

A bucket is private, S3-compatible object storage for uploads, user files, exports and static
assets. It works with every S3 client and SDK (AWS SDKs, `aws s3`, rclone, boto3, Laravel's
`s3` disk, Active Storage…). Servera runs it on [Garage](https://garagehq.deuxfleurs.fr) next to
the control plane ([ADR 0017](../adr/0017-object-storage.md)).

## Create one

- Dashboard: **Create → Bucket** on the project canvas.
- CLI: `servera bucket create Uploads`
- MCP: `create-bucket`

A bucket is a service on the canvas. **Each environment gets its own bucket and access key**, so
staging never touches production's files; a new environment gets its buckets when it is created.

## Use it from a service

Reference the bucket's variables from the service that uses it (Railway's names):

```bash
S3_BUCKET=${{Uploads.BUCKET}}
S3_ACCESS_KEY_ID=${{Uploads.ACCESS_KEY_ID}}
S3_SECRET_ACCESS_KEY=${{Uploads.SECRET_ACCESS_KEY}}
S3_ENDPOINT=${{Uploads.ENDPOINT}}
S3_REGION=${{Uploads.REGION}}
```

| Variable | Value |
|---|---|
| `BUCKET` | the S3 bucket name, e.g. `uploads-k3x9q2ab` |
| `ACCESS_KEY_ID`, `SECRET_ACCESS_KEY` | a key that can use this bucket only |
| `ENDPOINT` | `https://s3.<apps domain>` (covered by the apps wildcard DNS record) |
| `REGION` | `servera` |

Use **path-style** URLs (`endpoint/bucket/key`); most SDKs need one option for that:

| Client | Setting |
|---|---|
| AWS SDK for JavaScript v3 | `forcePathStyle: true` |
| boto3 | `Config(s3={"addressing_style": "path"})` |
| AWS CLI | `aws configure set default.s3.addressing_style path` |
| Laravel | `'use_path_style_endpoint' => true` |
| Rails Active Storage | `force_path_style: true` |
| rclone | `force_path_style = true` (provider `Other`) |

Presigned URLs, multipart uploads and the usual object operations work. There are no public
buckets: share files with presigned URLs, or serve them through your app.

## Credentials

The **Bucket** tab shows the endpoint, the credentials and the bucket's size. `servera bucket
credentials` prints them as a `.env` block. **Reset credentials** (`--reset`) issues a new key,
revokes the old one immediately and redeploys the services that reference the bucket.

## Off-site copies and restore

When a backup target is configured (Settings → Backups), every bucket is copied there **every
hour**: new and changed objects only, each encrypted with the installation's recovery key, plus an
encrypted manifest of the bucket's objects. Objects deleted from the bucket stay in the copy for 30
days. **Copy now** in the Bucket tab runs it immediately.

**Restore from copy** writes every object of the copy back into the bucket (replacing objects with
the same name, keeping the others). After losing a server, restore the control plane first
([disaster recovery](disaster-recovery.md)): its buckets then restore from their copies.

Between two copies, new objects exist on one disk only. Data that must never be lost between
hourly copies belongs in a database too, or in an application-level second write.

## Deleting

Deleting a bucket service (or its environment or project) revokes its keys at once. Its data is
removed **48 hours** later, so an operator can still recover a mistaken delete from Garage in that
window; the off-site copy is kept as described above.

## Limits

- Buckets live on the control-plane server's disk (`/var/lib/servera/storage`), not yet replicated
  across nodes; the hourly off-site copy is the protection against losing that disk.
- No bucket versioning, lifecycle rules or public website hosting yet.
