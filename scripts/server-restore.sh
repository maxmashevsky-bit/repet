#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")/.."
if [ "$#" -lt 2 ] || [ "$#" -gt 3 ] || [ "$2" != "--confirm-replace-data" ] ||
  { [ "$#" -eq 3 ] && [ "$3" != "--allow-legacy-unsigned" ]; }; then
  echo 'Usage: sh scripts/server-restore.sh backups/TIMESTAMP-PID --confirm-replace-data [--allow-legacy-unsigned]' >&2
  echo 'Stages and verifies a trusted backup, retains the previous database and files.' >&2
  exit 1
fi
legacy="${3:-}"
signing_key="${REPET_BACKUP_SIGNING_KEY_FILE:-}"
deletion_ledger="${REPET_RESTORE_ERASURE_LEDGER_FILE:-}"
if [ -n "$signing_key" ]; then
  test -f "$signing_key" && test ! -L "$signing_key" && test -r "$signing_key" || exit 1
  test "$(wc -c < "$signing_key")" -eq 45 || { echo 'Invalid backup signing key length' >&2; exit 1; }
elif [ -z "$legacy" ] || [ -n "$deletion_ledger" ]; then
  echo 'Configure REPET_BACKUP_SIGNING_KEY_FILE for a signed restore' >&2
  exit 1
fi
if [ -n "$deletion_ledger" ]; then
  test -f "$deletion_ledger" && test ! -L "$deletion_ledger" && test -r "$deletion_ledger" && test -s "$deletion_ledger" || exit 1
fi
src="$(CDPATH= cd -- "$1" && pwd)"
for payload in manifest.json database.dump objects.tar.gz; do
  file="$src/$payload"
  if [ ! -f "$file" ] || [ -L "$file" ] || [ ! -s "$file" ]; then
    echo "Backup requires a nonempty regular $payload; no symlinks" >&2
    exit 1
  fi
done
env_file="${REPET_ENV_FILE:-.env.production}"
compose_file="${REPET_COMPOSE_FILE:-compose.prod.yml}"
dc() { docker compose --env-file "$env_file" -f "$compose_file" "$@"; }
sql() {
  dc run --rm --no-deps -T -e 'PGOPTIONS=-c lock_timeout=5s -c statement_timeout=30s' db-restore-client \
    psql -X -d postgres -v ON_ERROR_STOP=1 -qAt "$@"
}
objects() { dc run --rm --no-deps -T --entrypoint sh api -ec "$1" sh "$old_dir" "$stage_dir"; }
mkdir -p backups
lock=backups/.maintenance.lock
id="$(date -u +%Y%m%dT%H%M%SZ)_$$"
stage_db="repet_restore_$id"
old_db="repet_before_$id"
stage_dir="/private/.restore-$id"
old_dir="/private/.before-$id"
journal="backups/restore-$id.log"
running=""
maintenance=0
success=0
old_oid=""
stage_oid=""
start_original() {
  for service in api web proxy; do
    for name in $running; do
      if [ "$name" = "$service" ]; then
        dc start --wait --wait-timeout 240 "$service" || return 1
        break
      fi
    done
  done
}
database_oid() { sql -c "select oid from pg_database where datname='$1'"; }
enable_connections() {
  [ "$(database_oid repet)" = "$1" ] &&
    sql -c 'ALTER DATABASE repet WITH ALLOW_CONNECTIONS true'
}
rollback() {
  # A failed stop may leave the application writing. Do not swap either resource.
  dc stop proxy web api || return 1
  current_oid="$(database_oid repet)" || return 1
  if [ "$current_oid" = "$stage_oid" ]; then
    [ "$(database_oid "$old_db")" = "$old_oid" ] || return 1
    sql <<SQL || return 1
BEGIN;
ALTER DATABASE repet WITH ALLOW_CONNECTIONS false;
ALTER DATABASE "$old_db" WITH ALLOW_CONNECTIONS false;
ALTER DATABASE repet RENAME TO "$stage_db";
ALTER DATABASE "$old_db" RENAME TO repet;
COMMIT;
SQL
  elif [ "$current_oid" != "$old_oid" ]; then
    return 1
  fi
  objects '
    previous="$1"; candidate="$2"; live=/private/objects
    test ! -L "$previous" && test ! -L "$live" || exit 1
    if [ -d "$previous" ]; then
      if [ -e "$live" ]; then
        test -d "$live" && test -d "$candidate" && test ! -L "$candidate" || exit 1
        test ! -e "$candidate/failed-objects" && test ! -L "$candidate/failed-objects" || exit 1
        mv "$live" "$candidate/failed-objects"
      fi
      mv "$previous" "$live"
    else
      test ! -e "$previous" && test -d "$candidate/objects" && test ! -L "$candidate/objects" || exit 1
    fi
    test -d "$live"
  ' || return 1
  enable_connections "$old_oid" || return 1
  if ! start_original; then
    dc stop proxy web api || echo 'Could not confirm services are stopped' >&2
    return 1
  fi
}
finish() {
  status=$?
  trap - 0
  trap '' 1 2 15
  if [ "$maintenance" = 1 ] && [ "$success" != 1 ]; then
    echo "Restore failed; rolling back. Journal: $journal" >&2
    if ! rollback; then
      printf 'recovery_incomplete=true\n' >> "$journal" || :
      echo "Automatic recovery incomplete. Verify services are stopped; inspect $journal. Maintenance lock retained: $lock" >&2
      exit 1
    fi
    printf 'rolled_back=true\n' >> "$journal" || :
    status=1
  fi
  rm -f "$lock/database.dump" "$lock/stream-ok" && rmdir "$lock" || status=1
  exit "$status"
}
if ! mkdir "$lock" 2>/dev/null; then echo 'Backup/restore holds the maintenance lock; check for incomplete recovery' >&2; exit 1; fi
trap finish 0
trap 'exit 130' 1 2 15
dc config --quiet
printf 'stage_database=%s\nprevious_database=%s\nstage_files=%s\nprevious_files=%s\n' "$stage_db" "$old_db" "$stage_dir" "$old_dir" > "$journal"

# All archive and schema work happens before the live application is stopped.
db_bytes="$(wc -c < "$src/database.dump")"
manifest_bytes="$(wc -c < "$src/manifest.json")"
set -- stage --destination "$stage_dir" --database-bytes "$((db_bytes + 0))" --manifest-bytes "$((manifest_bytes + 0))"
if [ -n "$legacy" ]; then set -- "$@" --allow-legacy-unsigned; fi
if [ -n "$signing_key" ]; then set -- "$@" --key-stdin; fi
{
  { [ -z "$signing_key" ] || cat "$signing_key"; } &&
    cat "$src/manifest.json" "$src/database.dump" "$src/objects.tar.gz" && : > "$lock/stream-ok"
} | dc run --rm --no-deps -T --entrypoint /app/backup-tool api "$@" > "$lock/database.dump"
test -f "$lock/stream-ok"
verified_bytes="$(wc -c < "$lock/database.dump")"
if ! test "$verified_bytes" -eq "$db_bytes"; then
  echo 'Verified dump did not reach the host intact; refusing to restore' >&2
  exit 1
fi
dc run --rm --no-deps -T db-restore-client createdb --maintenance-db=postgres -T template0 "$stage_db"
dc run --rm --no-deps -T db-restore-client psql -X -d "$stage_db" -v ON_ERROR_STOP=1 -q <<SQL
REVOKE ALL ON DATABASE "$stage_db" FROM public;
GRANT CONNECT, CREATE ON DATABASE "$stage_db" TO repet_migrate;
GRANT CONNECT ON DATABASE "$stage_db" TO repet_runtime,repet_backup;
ALTER SCHEMA public OWNER TO repet_migrate;
SQL
dc run --rm --no-deps -T db-restore-client pg_restore -d "$stage_db" --role=repet_migrate --single-transaction --exit-on-error --no-owner --no-acl < "$lock/database.dump"
rm "$lock/database.dump"
dc run --rm --no-deps -T db-maintenance migrate --database "$stage_db" --objects "$stage_dir/objects"
dc run --rm --no-deps -T db-restore-client psql -X -d "$stage_db" -v ON_ERROR_STOP=1 -q \
  -c 'set role repet_migrate' -f /opt/repet/postgres/grants.sql
objects '
  test ! -e "$1" && test ! -L "$1" || exit 1
  test -d /private/objects && test ! -L /private/objects || exit 1
  test -d "$2/objects" && test ! -L "$2/objects"
'
old_oid="$(sql -c "select oid from pg_database where datname='repet' and datallowconn")"
stage_oid="$(database_oid "$stage_db")"
if [ -z "$old_oid" ]; then
  echo 'Current database is missing or does not allow connections; inspect it before restoring' >&2
  exit 1
fi
test -n "$stage_oid"
test "$old_oid" != "$stage_oid"
previous_oid="$(database_oid "$old_db")"
test -z "$previous_oid"
running="$(dc ps --status running --services)"
printf 'previous_oid=%s\nstage_oid=%s\n' "$old_oid" "$stage_oid" >> "$journal"
for service in $running; do
  case "$service" in api|web|proxy) printf 'was_running=%s\n' "$service" >> "$journal";; esac
done
printf 'prepared=true\n' >> "$journal"
cutover_at="$(date -u +%s)"
maintenance=1
dc stop proxy web api
if [ -n "$deletion_ledger" ]; then
  cat "$signing_key" "$deletion_ledger" |
    dc run --rm --no-deps -T db-maintenance restore-deletions --database "$stage_db" --ledger-stdin
else
  dc run --rm --no-deps -T db-maintenance restore-deletions --database "$stage_db" </dev/null
fi
printf 'confirmed_erasures_applied=true\n' >> "$journal"
sql <<SQL
BEGIN;
ALTER DATABASE repet WITH ALLOW_CONNECTIONS false;
ALTER DATABASE "$stage_db" WITH ALLOW_CONNECTIONS false;
ALTER DATABASE repet RENAME TO "$old_db";
ALTER DATABASE "$stage_db" RENAME TO repet;
COMMIT;
SQL
objects '
  previous="$1"; candidate="$2"
  test ! -e "$previous" && test ! -L "$previous" || exit 1
  test -d /private/objects && test ! -L /private/objects || exit 1
  test -d "$candidate/objects" && test ! -L "$candidate/objects" || exit 1
  mv /private/objects "$previous"
  mv "$candidate/objects" /private/objects
'
enable_connections "$stage_oid"
start_original
success=1
if ! printf 'activated=true\n' >> "$journal"; then
  echo "Restore is active, but the final journal entry failed: $journal" >&2
  exit 1
fi
resumed_at="$(date -u +%s)"
printf 'Restore cutover: %s seconds\n' "$((resumed_at - cutover_at))" >&2
printf 'Restore activated. Previous database: %s; previous files: %s.\nKeep both until login, private downloads and counts are checked. Journal: %s\n' "$old_db" "$old_dir" "$journal"
