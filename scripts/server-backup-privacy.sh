#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")/.."
case "${1:-}" in
  export) test "$#" -eq 1 || exit 2 ;;
  process) test "$#" -eq 4 && test "$4" = --confirm-approved-deletion || exit 2 ;;
  *) echo 'Usage: server-backup-privacy.sh export | process ACCOUNT_UUID POLICY_VERSION --confirm-approved-deletion' >&2; exit 2 ;;
esac
: "${REPET_BACKUP_SIGNING_KEY_FILE:?Configure the backup signing key file}"
: "${REPET_ERASURE_LEDGER_DIR:?Configure independent protected deletion ledger storage}"
test -d "$REPET_ERASURE_LEDGER_DIR" && test ! -L "$REPET_ERASURE_LEDGER_DIR" && test -w "$REPET_ERASURE_LEDGER_DIR" || exit 1
test -f "$REPET_BACKUP_SIGNING_KEY_FILE" && test ! -L "$REPET_BACKUP_SIGNING_KEY_FILE" && test -r "$REPET_BACKUP_SIGNING_KEY_FILE" || exit 1
test "$(wc -c < "$REPET_BACKUP_SIGNING_KEY_FILE")" -eq 45 || exit 1

env_file="${REPET_ENV_FILE:-.env.production}"
compose_file="${REPET_COMPOSE_FILE:-compose.prod.yml}"
backup_tool() {
  docker compose --env-file "$env_file" -f "$compose_file" run --rm --no-deps -T db-maintenance "$@"
}
mkdir -p backups
lock=backups/.maintenance.lock
if ! mkdir "$lock" 2>/dev/null; then echo 'Backup, restore or privacy processing holds the maintenance lock' >&2; exit 1; fi
pending=
finish() {
  status=$?
  trap - 0
  if [ -n "$pending" ]; then rm -f "$pending" || status=1; fi
  rmdir "$lock" || status=1
  exit "$status"
}
trap finish 0
trap 'exit 130' 1 2 15
pending="$(mktemp "$REPET_ERASURE_LEDGER_DIR/.erasures.XXXXXX")"
ledger="$REPET_ERASURE_LEDGER_DIR/erasures-$(date -u +%Y%m%dT%H%M%SZ)-$$.json"
test ! -e "$ledger" && test ! -L "$ledger" || exit 1
case "$1" in
  process) set -- process-deletion --account "$2" --policy-version "$3" --confirm-approved-deletion ;;
  export) set -- export-deletions ;;
esac
backup_tool "$@" --key-stdin < "$REPET_BACKUP_SIGNING_KEY_FILE" > "$pending"
if [ ! -s "$pending" ] || ! mv "$pending" "$ledger"; then
  echo 'Could not publish the erasure ledger. Retry export before relying on an older database backup.' >&2
  exit 1
fi
pending=
printf 'Erasure ledger: %s\n' "$ledger"
