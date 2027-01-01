#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")/.."
env_file="${REPET_ENV_FILE:-.env.production}"
compose_file="${REPET_COMPOSE_FILE:-compose.prod.yml}"
dc() { docker compose --env-file "$env_file" -f "$compose_file" "$@"; }
: "${REPET_BACKUP_SIGNING_KEY_FILE:?Configure the backup signing key file}"
signing_key="$REPET_BACKUP_SIGNING_KEY_FILE"
test -f "$signing_key" && test ! -L "$signing_key" && test -r "$signing_key" || exit 1
test "$(wc -c < "$signing_key")" -eq 45 || { echo 'Signing key must contain one 32-byte Base64 key and a newline' >&2; exit 1; }
mkdir -p backups
lock=backups/.maintenance.lock
dest="backups/$(date -u +%Y%m%dT%H%M%SZ)-$$"
partial="$dest.partial"
running=""
stopped=0
partial_created=0
start_original() {
  for service in api web proxy; do
    if was_running "$service"; then
      dc start --wait --wait-timeout 240 "$service" || return 1
    fi
  done
}
was_running() {
  for name in $running; do
    if [ "$name" = "$1" ]; then return 0; fi
  done
  return 1
}
finish() {
  status=$?
  trap - 0
  trap '' 1 2 15
  if [ "$partial_created" = 1 ]; then rm -rf "$partial" || status=1; fi
  if [ "$stopped" = 1 ] && ! start_original; then
    echo "Backup could not recover the previous services; inspect Compose. Maintenance lock retained: $lock" >&2
    exit 1
  fi
  rm -f "$lock/stream-ok" && rmdir "$lock" || status=1
  exit "$status"
}
if ! mkdir "$lock" 2>/dev/null; then echo 'Backup/restore holds the maintenance lock; check for incomplete recovery' >&2; exit 1; fi
trap finish 0
trap 'exit 130' 1 2 15
dc config --quiet
running="$(dc ps --status running --services)"
was_running api || { echo 'API must be running before backup' >&2; exit 1; }
mkdir "$partial"
partial_created=1
interrupted_at="$(date -u +%s)"
stopped=1
dc stop proxy web api
dc run --rm --no-deps -T db-backup-client pg_dump -d repet --format=custom --no-owner --no-acl > "$partial/database.dump"
dc run --rm --no-deps -T --entrypoint tar api -C /private -cf - objects > "$partial/objects.tar"
# The snapshots are immutable now; resume traffic before re-reading them for validation.
start_original
stopped=0
resumed_at="$(date -u +%s)"
printf 'Backup write interruption: %s seconds\n' "$((resumed_at - interrupted_at))" >&2
# Compress the immutable archive while the original services are available.
gzip -c "$partial/objects.tar" > "$partial/objects.tar.gz"
rm "$partial/objects.tar"
db_bytes="$(wc -c < "$partial/database.dump")"
{ cat "$signing_key" "$partial/database.dump" "$partial/objects.tar.gz" && : > "$lock/stream-ok"; } |
  dc run --rm --no-deps -T --entrypoint /app/backup-tool api manifest --key-stdin --database-bytes "$((db_bytes + 0))" > "$partial/manifest.json"
test -f "$lock/stream-ok"
test -s "$partial/manifest.json"
printf 'Database and private files; keep secret configuration separately. Verify on an isolated stack before use.\n' > "$partial/README.txt"
test ! -e "$dest" && test ! -L "$dest" || exit 1
mv "$partial" "$dest"
partial_created=0
printf 'Backup: %s\n' "$dest"
