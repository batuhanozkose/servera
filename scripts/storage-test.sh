#!/usr/bin/env bash
# Object storage end to end against the local dev stack (ADR 0017), with the AWS CLI as the client:
#   1. a bucket service gets a bucket and credentials; objects go up and come back through the
#      public S3 endpoint; anonymous access is refused
#   2. one bucket's key cannot touch another bucket
#   3. an app's ${{Bucket.X}} references resolve to the bucket's credentials
#   4. a new environment gets its own bucket and credentials
#   5. resetting the credentials revokes the old key
#   6. off-site copy: objects are copied encrypted to the backup target, and a bucket that lost
#      its objects is restored from that copy (skipped when a backup target is already set)
#   7. deleting the bucket service revokes its key at once, and its data is removed after the
#      purge delay (shortened to 0 for the test; 48 hours normally)
#   8. the CLI: bucket create, list, credentials and delete
#
# Usage: make build-cli && scripts/storage-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
PROJECT=storage-test-$RANDOM
CLI=${SERVERA_CLI:-$(cd "$(dirname "$0")/.." && pwd)/bin/servera}
export SERVERA_CONFIG=$WORK/config.json NO_COLOR=1

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }

# The AWS CLI in a container, reaching the endpoint through the host's edge, path-style URLs.
printf '[default]\ns3 =\n  addressing_style = path\n' >"$WORK/aws-config"
s3() { # s3 KEY SECRET ENDPOINT args...
  local key=$1 secret=$2 endpoint=$3
  shift 3
  docker run --rm --add-host "${endpoint#*://}:host-gateway" -v "$WORK:/work" -w /work \
    -e AWS_ACCESS_KEY_ID="$key" -e AWS_SECRET_ACCESS_KEY="$secret" -e AWS_DEFAULT_REGION=servera \
    -e AWS_CONFIG_FILE=/work/aws-config amazon/aws-cli --endpoint-url "$endpoint" "$@"
}
# bucket SERVICE ENV: waits for the bucket and prints its JSON.
bucket() {
  for _ in $(seq 1 30); do
    if out=$(api GET "/services/$1/bucket?environment=$2" 2>/dev/null); then echo "$out"; return; fi
    sleep 1
  done
  fail "bucket of $1 not ready"
}

ROOT=$(cd "$(dirname "$0")/.." && pwd)
COMPOSE=(docker compose -f "$ROOT/deploy/dev/compose.yaml" --env-file "$ROOT/deploy/dev/.env")
login() {
  for _ in $(seq 1 30); do api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null 2>&1 && return; sleep 2; done
  fail "cannot log in"
}

cleanup() {
  [ -n "${TOKEN_ID:-}" ] && api DELETE "/tokens/$TOKEN_ID" >/dev/null 2>&1
  [ -n "${OWN_TARGET:-}" ] && api DELETE /settings/backup-target >/dev/null 2>&1
  if [ -n "${PID:-}" ]; then api DELETE "/projects/$PID" "{\"confirmName\":\"$PROJECT\"}" >/dev/null 2>&1 || true; fi
  "${COMPOSE[@]}" up -d servera-server >/dev/null 2>&1 || true # back to the normal purge delay
  rm -rf "$WORK"
}
trap cleanup EXIT

# Deleted buckets are purged right away in this test instead of after 48 hours.
SERVERA_BUCKET_PURGE_SECONDS=0 "${COMPOSE[@]}" up -d servera-server >/dev/null
login
docker pull -q amazon/aws-cli >/dev/null

step "1. A bucket, objects through the public endpoint"
P=$(api POST /projects "{\"name\":\"$PROJECT\"}")
PID=$(echo "$P" | json 'd["project"]["id"]')
ENV=$(echo "$P" | json 'd["environment"]["id"]')
UP=$(api POST "/projects/$PID/services" '{"template":"bucket","name":"Uploads"}' | json 'd["id"]')
B=$(bucket "$UP" "$ENV")
NAME=$(echo "$B" | json 'd["bucket"]')
KEY=$(echo "$B" | json 'd["accessKeyId"]')
SECRET=$(echo "$B" | json 'd["secretAccessKey"]')
EP=$(echo "$B" | json 'd["endpoint"]')
ok "bucket $NAME at $EP"
echo "hello from $PROJECT" >"$WORK/hello.txt"
s3 "$KEY" "$SECRET" "$EP" s3 cp hello.txt "s3://$NAME/dir/hello.txt" >/dev/null || fail "upload"
s3 "$KEY" "$SECRET" "$EP" s3 cp "s3://$NAME/dir/hello.txt" back.txt >/dev/null || fail "download"
cmp -s "$WORK/hello.txt" "$WORK/back.txt" && ok "object uploaded and downloaded intact" || fail "object differs"
s3 "$KEY" "$SECRET" "$EP" s3 ls "s3://$NAME/dir/" | grep -c hello.txt >/dev/null && ok "listing shows it" || fail "listing"
head -c 25000000 /dev/urandom >"$WORK/big.bin" # above the CLI's 8 MB threshold: a multipart upload
s3 "$KEY" "$SECRET" "$EP" s3 cp big.bin "s3://$NAME/big.bin" >/dev/null || fail "multipart upload"
s3 "$KEY" "$SECRET" "$EP" s3 cp "s3://$NAME/big.bin" big.back >/dev/null || fail "large download"
cmp -s "$WORK/big.bin" "$WORK/big.back" && ok "25 MB multipart upload and download intact" || fail "large object differs"
s3 "$KEY" "$SECRET" "$EP" s3 rm "s3://$NAME/big.bin" >/dev/null && ok "delete through the edge" || fail "delete"
URLSIGNED=$(s3 "$KEY" "$SECRET" "$EP" s3 presign "s3://$NAME/dir/hello.txt" --expires-in 60)
[ "$(curl -sS "${URLSIGNED}")" = "hello from $PROJECT" ] && ok "presigned URL works" || fail "presigned URL"
CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$EP/$NAME/dir/hello.txt")
[ "$CODE" = 403 ] && ok "anonymous access refused (403)" || fail "anonymous access answered $CODE"
for _ in $(seq 1 20); do [ "$(api GET "/services/$UP/bucket?environment=$ENV" | json 'd.get("objects", 0)')" = 1 ] && break; sleep 1; done
[ "$(api GET "/services/$UP/bucket?environment=$ENV" | json 'd.get("objects", 0)')" = 1 ] && ok "usage counts the object" || fail "usage"

step "2. Isolation between buckets"
OTHER=$(api POST "/projects/$PID/services" '{"template":"bucket","name":"Other"}' | json 'd["id"]')
ONAME=$(bucket "$OTHER" "$ENV" | json 'd["bucket"]')
if s3 "$KEY" "$SECRET" "$EP" s3 ls "s3://$ONAME/" >/dev/null 2>&1; then fail "a key listed another bucket"; fi
if s3 "$KEY" "$SECRET" "$EP" s3 cp hello.txt "s3://$ONAME/x.txt" >/dev/null 2>&1; then fail "a key wrote to another bucket"; fi
ok "Uploads' key cannot read or write Other"

step "3. References from an app"
WEB=$(api POST "/projects/$PID/services" '{"name":"web","variables":{"S3_BUCKET":"${{Uploads.BUCKET}}","S3_ENDPOINT":"${{Uploads.ENDPOINT}}","S3_SECRET":"${{Uploads.SECRET_ACCESS_KEY}}","S3_REGION":"${{Uploads.REGION}}"}}' | json 'd["id"]')
R=$(api GET "/services/$WEB/variables?environment=$ENV")
[ "$(echo "$R" | json 'd["resolved"]["S3_BUCKET"]')" = "$NAME" ] && ok "BUCKET resolves" || fail "BUCKET reference"
[ "$(echo "$R" | json 'd["resolved"]["S3_SECRET"]')" = "$SECRET" ] && ok "SECRET_ACCESS_KEY resolves" || fail "secret reference"
[ "$(echo "$R" | json 'd["resolved"]["S3_ENDPOINT"]')" = "$EP" ] && ok "ENDPOINT resolves" || fail "endpoint reference"
[ "$(echo "$R" | json 'd["resolved"]["S3_REGION"]')" = servera ] && ok "REGION resolves" || fail "region reference"

step "4. A new environment gets its own bucket"
STG=$(api POST "/projects/$PID/environments" "{\"name\":\"staging\",\"from\":\"$ENV\"}" | json 'd["id"]')
SB=$(bucket "$UP" "$STG")
SNAME=$(echo "$SB" | json 'd["bucket"]')
[ "$SNAME" != "$NAME" ] && ok "staging has bucket $SNAME" || fail "staging shares production's bucket"
[ "$(api GET "/services/$WEB/variables?environment=$STG" | json 'd["resolved"]["S3_BUCKET"]')" = "$SNAME" ] && ok "staging references resolve to staging's bucket" || fail "staging references"
if s3 "$(echo "$SB" | json 'd["accessKeyId"]')" "$(echo "$SB" | json 'd["secretAccessKey"]')" "$EP" s3 ls "s3://$NAME/" >/dev/null 2>&1; then
  fail "staging's key read production's bucket"
fi
ok "staging's key cannot read production's bucket"

step "5. Reset credentials"
NEW=$(api POST "/services/$UP/bucket/credentials?environment=$ENV" '{}')
NKEY=$(echo "$NEW" | json 'd["accessKeyId"]')
NSECRET=$(echo "$NEW" | json 'd["secretAccessKey"]')
[ "$NKEY" != "$KEY" ] || fail "same key after reset"
if s3 "$KEY" "$SECRET" "$EP" s3 ls "s3://$NAME/" >/dev/null 2>&1; then fail "old key still works"; fi
s3 "$NKEY" "$NSECRET" "$EP" s3 ls "s3://$NAME/dir/" | grep -c hello.txt >/dev/null && ok "new key works, old key revoked, data kept" || fail "new key"

step "6. Off-site copy and restore"
if [ "$(api GET /settings/backup-target | json 'd["configured"]')" = True ]; then
  ok "skipped: this installation already has a backup target (not overwriting it)"
else
  # The off-site target is another bucket of the same Garage, reached on the system network.
  OB=$(bucket "$(api POST "/projects/$PID/services" '{"template":"bucket","name":"Offsite"}' | json 'd["id"]')" "$ENV")
  OBNAME=$(echo "$OB" | json 'd["bucket"]')
  OBKEY=$(echo "$OB" | json 'd["accessKeyId"]')
  OBSECRET=$(echo "$OB" | json 'd["secretAccessKey"]')
  api PUT /settings/backup-target "{\"type\":\"s3\",\"prefix\":\"servera\",\"s3\":{\"endpoint\":\"servera-storage:3900\",\"region\":\"servera\",\"bucket\":\"$OBNAME\",\"accessKey\":\"$OBKEY\",\"secretKey\":\"$OBSECRET\",\"insecure\":true,\"pathStyle\":true}}" >/dev/null
  OWN_TARGET=1
  ASSETS=$(api POST "/projects/$PID/services" '{"template":"bucket","name":"Assets"}' | json 'd["id"]')
  AB=$(bucket "$ASSETS" "$ENV")
  ANAME=$(echo "$AB" | json 'd["bucket"]')
  AKEY=$(echo "$AB" | json 'd["accessKeyId"]')
  ASECRET=$(echo "$AB" | json 'd["secretAccessKey"]')
  echo "secret plans $PROJECT" >"$WORK/plans.txt"
  head -c 300000 /dev/urandom >"$WORK/blob.bin"
  s3 "$AKEY" "$ASECRET" "$EP" s3 cp plans.txt "s3://$ANAME/docs/plans.txt" >/dev/null
  s3 "$AKEY" "$ASECRET" "$EP" s3 cp blob.bin "s3://$ANAME/blob.bin" >/dev/null
  [ "$(api POST "/services/$ASSETS/bucket/mirror?environment=$ENV" '{}' | json 'd["uploaded"]')" = 2 ] && ok "2 objects copied off-site" || fail "mirror"
  [ "$(api POST "/services/$ASSETS/bucket/mirror?environment=$ENV" '{}' | json 'd["uploaded"]')" = 0 ] && ok "unchanged objects are not copied again" || fail "mirror is not incremental"
  s3 "$OBKEY" "$OBSECRET" "$EP" s3 cp --recursive "s3://$OBNAME/servera/buckets/" offsite/ >/dev/null
  ls "$WORK"/offsite/*/*/manifest.json.age >/dev/null 2>&1 && ok "manifest stored off-site" || fail "no manifest off-site"
  if grep -rc "secret plans" "$WORK/offsite" | grep -vc ':0$' >/dev/null; then fail "off-site copy is not encrypted"; fi
  ok "off-site copy is encrypted"
  s3 "$AKEY" "$ASECRET" "$EP" s3 rm --recursive "s3://$ANAME/" >/dev/null
  [ -z "$(s3 "$AKEY" "$ASECRET" "$EP" s3 ls "s3://$ANAME/" --recursive)" ] || fail "bucket not emptied"
  CODE=$(curl -sS -o "$WORK/mirror.json" -w '%{http_code}' -b "$JAR" -X POST "$URL/api/v1/services/$ASSETS/bucket/mirror?environment=$ENV" -H "Origin: $URL")
  [ "$CODE" = 409 ] && grep -c 'is empty' "$WORK/mirror.json" >/dev/null && ok "an emptied bucket does not wipe its off-site copy" || fail "mirror of an empty bucket answered $CODE: $(cat "$WORK/mirror.json")"
  # Disaster: storage lost the bucket entirely (a new disk, a rebuilt server).
  docker exec servera-storage /garage bucket delete --yes "$ANAME" >/dev/null 2>&1 || fail "could not delete the bucket in Garage"
  api POST "/services/$ASSETS/bucket/restore?environment=$ENV" '{}' >/dev/null
  for _ in $(seq 1 60); do
    STATE=$(api GET "/services/$ASSETS/bucket?environment=$ENV" | json 'd["backup"]["restoreState"]')
    [ "$STATE" = running ] || break
    sleep 1
  done
  [ "$STATE" = succeeded ] || fail "restore $STATE: $(api GET "/services/$ASSETS/bucket?environment=$ENV" | json 'd["backup"]["restoreDetail"]')"
  # The bucket was created again with a new key.
  AB=$(bucket "$ASSETS" "$ENV")
  AKEY=$(echo "$AB" | json 'd["accessKeyId"]')
  ASECRET=$(echo "$AB" | json 'd["secretAccessKey"]')
  s3 "$AKEY" "$ASECRET" "$EP" s3 cp "s3://$ANAME/docs/plans.txt" plans.back >/dev/null
  s3 "$AKEY" "$ASECRET" "$EP" s3 cp "s3://$ANAME/blob.bin" blob.back >/dev/null
  cmp -s "$WORK/plans.txt" "$WORK/plans.back" && cmp -s "$WORK/blob.bin" "$WORK/blob.back" && ok "lost bucket recreated and restored from the off-site copy, byte for byte" || fail "restored objects differ"
  api DELETE /settings/backup-target >/dev/null
  OWN_TARGET=""
fi

step "7. Deleting the bucket service"
api DELETE "/services/$UP" '{"confirmName":"Uploads"}' >/dev/null
for _ in $(seq 1 20); do s3 "$NKEY" "$NSECRET" "$EP" s3 ls "s3://$NAME/" >/dev/null 2>&1 || break; sleep 1; done
if s3 "$NKEY" "$NSECRET" "$EP" s3 ls "s3://$NAME/" >/dev/null 2>&1; then fail "key still works after deleting the bucket service"; fi
ok "keys revoked on delete"
garage_buckets() { docker exec servera-storage /garage bucket list 2>/dev/null; }
for _ in $(seq 1 20); do garage_buckets | grep -c "$NAME" >/dev/null || break; sleep 1; done
if garage_buckets | grep -c "$NAME" >/dev/null; then fail "deleted bucket's data still there after the purge delay"; fi
ok "data removed after the purge delay"
garage_buckets | grep -c "$ONAME" >/dev/null && ok "other buckets untouched" || fail "another bucket was removed"

step "8. CLI"
[ -x "$CLI" ] || fail "build the CLI first: make build-cli"
T=$(api POST /tokens '{"name":"storage-test","expiresInDays":1}')
TOKEN_ID=$(echo "$T" | json 'd["id"]')
export SERVERA_URL=$URL SERVERA_TOKEN
SERVERA_TOKEN=$(echo "$T" | json 'd["token"]')
cli() { "$CLI" "$@" --project "$PROJECT" --environment production; }
cli bucket create Media >"$WORK/create.out" || fail "bucket create"
grep -c 'Created bucket media-' "$WORK/create.out" >/dev/null && ok "bucket create" || { cat "$WORK/create.out"; fail "bucket create output"; }
cli bucket list | grep -c Media >/dev/null && ok "bucket list" || fail "bucket list"
CREDS=$(cli bucket credentials Media)
grep -c '^SECRET_ACCESS_KEY=' <<<"$CREDS" >/dev/null && grep -c "^ENDPOINT=$EP" <<<"$CREDS" >/dev/null && ok "bucket credentials (env format)" || fail "bucket credentials: $CREDS"
MKEY=$(sed -n 's/^ACCESS_KEY_ID=//p' <<<"$CREDS")
[ "$(cli bucket credentials Media --reset -y --json | json 'd["accessKeyId"]')" != "$MKEY" ] && ok "bucket credentials --reset" || fail "reset via CLI"
cli bucket delete Media -y >/dev/null && ok "bucket delete" || fail "bucket delete"
if cli bucket list | grep -c Media >/dev/null; then fail "deleted bucket still listed"; fi

printf '\n\033[1;32mStorage test passed.\033[0m\n'
