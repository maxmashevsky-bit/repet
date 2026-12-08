#!/bin/sh
# Create the local bundle and copy it to the configured encrypted restic repository.
# An existing complete bundle can be passed to retry an upload.
set -eu
umask 077
cd "$(dirname "$0")/.."
: "${RESTIC_REPOSITORY_FILE:?Configure the private restic repository file}"
: "${RESTIC_PASSWORD_FILE:?Configure the restic password file}"
: "${REPET_BACKUP_SIGNING_KEY_FILE:?Configure the backup signing key file}"
signing_key=$REPET_BACKUP_SIGNING_KEY_FILE
test -r "$RESTIC_REPOSITORY_FILE" && test -r "$RESTIC_PASSWORD_FILE" || exit 1
test -z "${RESTIC_REPOSITORY:-}" && test -z "${RESTIC_PASSWORD:-}" && test -z "${RESTIC_PASSWORD_COMMAND:-}" || exit 1
test -f "$signing_key" && test ! -L "$signing_key" && test -r "$signing_key" || exit 1
test "$(wc -c < "$signing_key")" -eq 45 || { echo 'Invalid backup signing key length' >&2; exit 1; }
command -v restic >/dev/null
case $# in
  0)
    result=$(sh scripts/server-backup.sh)
    printf '%s\n' "$result"
    bundle=$(printf '%s\n' "$result" | awk '/^Backup: backups\/[0-9]+T[0-9]+Z-[0-9]+$/ { print $2 }')
    ;;
  1) bundle=$1 ;;
  *) echo "Usage: sh scripts/server-backup-offsite.sh [backups/TIMESTAMP-PID]" >&2; exit 2 ;;
esac
case "$bundle" in
  backups/*) ;;
  *) echo 'Specify a completed backup under backups/' >&2; exit 2 ;;
esac
name=${bundle#backups/}
case "$name" in
  *[!0-9TZ-]*) echo 'Invalid backup directory name' >&2; exit 2 ;;
esac
printf '%s\n' "$name" | grep -Eq '^[0-9]{8}T[0-9]{6}Z-[0-9]+$'
test -d backups && test ! -L backups && test -d "$bundle" && test ! -L "$bundle" || exit 1
for file in database.dump objects.tar.gz manifest.json; do
  if [ ! -f "$bundle/$file" ] || [ -L "$bundle/$file" ] || [ ! -s "$bundle/$file" ]; then
    echo "Backup requires a nonempty regular $file; no symlinks" >&2
    exit 1
  fi
done

env_file="${REPET_ENV_FILE:-.env.production}"
compose_file="${REPET_COMPOSE_FILE:-compose.prod.yml}"
db_bytes="$(wc -c < "$bundle/database.dump")"
manifest_bytes="$(wc -c < "$bundle/manifest.json")"
cat "$signing_key" "$bundle/manifest.json" "$bundle/database.dump" "$bundle/objects.tar.gz" |
  docker compose --env-file "$env_file" -f "$compose_file" run --rm --no-deps -T --entrypoint /app/backup-tool api \
    verify --manifest-bytes "$((manifest_bytes + 0))" --database-bytes "$((db_bytes + 0))"
# Re-read the payload even when restic has an earlier snapshot with matching metadata.
restic backup --force --tag repet --tag "$name" -- "$bundle"
