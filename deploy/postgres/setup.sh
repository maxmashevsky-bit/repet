#!/bin/sh
set -eu
sql_dir=$(CDPATH= cd -- "$(dirname "$0")" && pwd)

read_password() {
  if [ -n "$1" ]; then cat "$1"; else printf '%s' "$2"; fi
}

PGPASSWORD=$(read_password "${REPET_DB_ADMIN_PASSWORD_FILE:-}" "${REPET_DB_ADMIN_PASSWORD:-}")
REPET_DB_RUNTIME_PASSWORD=$(read_password "${REPET_DB_RUNTIME_PASSWORD_FILE:-}" "${REPET_DB_RUNTIME_PASSWORD:-}")
REPET_DB_MIGRATE_PASSWORD=$(read_password "${REPET_DB_MIGRATE_PASSWORD_FILE:-}" "${REPET_DB_MIGRATE_PASSWORD:-}")
REPET_DB_BACKUP_PASSWORD=$(read_password "${REPET_DB_BACKUP_PASSWORD_FILE:-}" "${REPET_DB_BACKUP_PASSWORD:-}")
REPET_DB_RESTORE_PASSWORD=$(read_password "${REPET_DB_RESTORE_PASSWORD_FILE:-}" "${REPET_DB_RESTORE_PASSWORD:-}")
: "${PGPASSWORD:?Set the bootstrap credential}"
: "${REPET_DB_RUNTIME_PASSWORD:?Set a runtime credential}"
: "${REPET_DB_MIGRATE_PASSWORD:?Set a migration credential}"
: "${REPET_DB_BACKUP_PASSWORD:?Set a backup credential}"
: "${REPET_DB_RESTORE_PASSWORD:?Set a restore credential}"
seen=:
for password in "$REPET_DB_RUNTIME_PASSWORD" "$REPET_DB_MIGRATE_PASSWORD" "$REPET_DB_BACKUP_PASSWORD" "$REPET_DB_RESTORE_PASSWORD"; do
  case "$password" in *[!A-Za-z0-9._~-]*) echo 'Database credentials must be single-line URL-safe strings' >&2; exit 1 ;; esac
  if [ "$password" = "$PGPASSWORD" ]; then
    echo 'Database roles require distinct credentials' >&2
    exit 1
  fi
  case "$seen" in *":$password:"*) echo 'Database roles require distinct credentials' >&2; exit 1 ;; esac
  seen="$seen$password:"
done
export PGPASSWORD REPET_DB_RUNTIME_PASSWORD REPET_DB_MIGRATE_PASSWORD REPET_DB_BACKUP_PASSWORD REPET_DB_RESTORE_PASSWORD
exec psql -X -w -v ON_ERROR_STOP=1 --single-transaction --file="$sql_dir/setup.sql"
