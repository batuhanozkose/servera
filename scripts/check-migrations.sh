#!/usr/bin/env bash
# Enforces the migration rules of ADR 0021:
#
#   1. a migration that is part of a release never changes;
#   2. a migration newer than the last release only expands the schema, so the previous release
#      keeps working on it. Dropping or renaming a table or column, changing a column's type,
#      making a column NOT NULL or adding a NOT NULL column without a default is a "contract" step
#      and needs a line `-- servera:contract <why the previous release no longer uses it>`.
#
# Only the Up part of each migration is checked. The last release is the newest v* tag reachable
# from HEAD (CI checks out with tags); without one, only rule 2 runs, against every migration.
#
# Usage: scripts/check-migrations.sh [--since TAG]
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIR=internal/db/migrations
SINCE=""
[ "${1:-}" = "--since" ] && SINCE=${2:?--since needs a tag}
cd "$ROOT"
[ -n "$SINCE" ] || SINCE=$(git describe --tags --abbrev=0 --match 'v*' 2>/dev/null || true)

failed=0
fail() { printf '\033[31m✖ %s\033[0m\n' "$*" >&2; failed=1; }

released=""
if [ -n "$SINCE" ]; then
  released=$(git ls-tree --name-only "$SINCE" "$DIR/" | sed "s|^$DIR/||")
  for f in $released; do
    if [ ! -f "$DIR/$f" ]; then
      fail "$f is part of $SINCE and was removed"
    elif ! git diff --quiet "$SINCE" -- "$DIR/$f"; then
      fail "$f is part of $SINCE and was changed; add a new migration instead"
    fi
  done
fi

for path in "$DIR"/*.sql; do
  f=$(basename "$path")
  grep -qxF "$f" <<<"$released" && continue
  grep -qE '^[[:space:]]*--[[:space:]]*servera:contract[[:space:]]+[^[:space:]]' "$path" && continue
  # The Up part, comments removed, one statement per line.
  stmts=$(awk '/^--[[:space:]]*\+goose[[:space:]]+Down/{exit} {sub(/--.*/, ""); printf "%s ", $0}' "$path" |
    tr ';' '\n' | tr '[:lower:]' '[:upper:]' | sed -E 's/[[:space:]]+/ /g')
  while IFS= read -r s; do
    [ -n "${s// /}" ] || continue
    why=""
    case "$s" in
      *"DROP TABLE"* | *"DROP VIEW"* | *"DROP TYPE"* | *"DROP FUNCTION"* | *"DROP SCHEMA"*) why="drops an object" ;;
      *"DROP COLUMN"*) why="drops a column" ;;
      *" RENAME "*) why="renames" ;;
      *"ALTER COLUMN"*" TYPE "*) why="changes a column's type" ;;
      *"SET NOT NULL"*) why="makes a column NOT NULL" ;;
      *"ADD COLUMN"*"NOT NULL"*) [[ "$s" == *DEFAULT* ]] || why="adds a NOT NULL column without a default" ;;
    esac
    [ -z "$why" ] || fail "$f $why, which breaks the previous release (ADR 0021): split it into expand and contract, or mark it '-- servera:contract <reason>'"
  done <<<"$stmts"
done

[ "$failed" -eq 0 ] || exit 1
printf '\033[32m✔ migrations are compatible with %s\033[0m\n' "${SINCE:-the previous release}"
