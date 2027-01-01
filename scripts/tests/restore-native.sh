#!/bin/sh
# Exercise the real backup/restore scripts with a disposable native or Docker PG cluster.
set -eu
umask 077
cd "$(dirname "$0")/../.."
repo="$PWD"
use_docker="${REPET_TEST_PG_DOCKER:-0}"
if [ "$use_docker" = 1 ]; then
  REPET_NATIVE_DOCKER="$(command -v docker)"
  export REPET_NATIVE_DOCKER
else
  : "${REPET_TEST_PG_BIN:?Set REPET_TEST_PG_BIN or REPET_TEST_PG_DOCKER=1}"
  REPET_TEST_PG_BIN="$(CDPATH= cd -- "$REPET_TEST_PG_BIN" && pwd)"
fi
mkdir -p tmp
root="$(mktemp -d "$repo/tmp/pgr.XXXXXX")"
started=0
container=
finish() {
  status=$?
  trap - 0
  if [ "$started" = 1 ]; then
    "$REPET_TEST_PG_BIN/pg_ctl" -D "$root/db" -m immediate -w stop >/dev/null || status=1
  fi
  if [ -n "$container" ]; then
    "$REPET_NATIVE_DOCKER" stop "$container" >/dev/null || status=1
  fi
  if [ "$status" -eq 0 ]; then rm -rf "$root"; else printf 'Test artifacts: %s\n' "$root" >&2; fi
  exit "$status"
}
trap finish 0
trap 'exit 130' 1 2 15
mkdir -p "$root/socket" "$root/private/objects" "$root/scripts" "$root/bin" "$root/independent-ledger"
cp scripts/server-backup.sh scripts/server-restore.sh scripts/server-backup-privacy.sh "$root/scripts/"
cp scripts/tests/restore-native-compose.mjs "$root/bin/compose.mjs"
printf '%s\n' '#!/bin/sh' 'exec node -- "$REPET_NATIVE_ROOT/bin/compose.mjs" "$@"' > "$root/bin/docker"
chmod 700 "$root/bin/docker"
go -C services/core build -buildvcs=false -o "$root/bin/api" ./cmd/api
go -C services/core build -buildvcs=false -o "$root/bin/backup-tool" ./cmd/backup-tool

unset PGSERVICE PGOPTIONS PGHOSTADDR PGPASSWORD DATABASE_URL_FILE
export PGHOST="$root/socket" PGPORT=15461 PGUSER=repet PGDATABASE=repet
: > "$root/pgpass"
export PGPASSFILE="$root/pgpass" PGSERVICEFILE=/dev/null
export REPET_NATIVE_ROOT="$root" REPET_NATIVE_CORE="$repo/services/core"
export REPET_ENV_FILE=.env.native-test REPET_COMPOSE_FILE=compose.native-test.yml
export REPET_BACKUP_SIGNING_KEY_FILE="$root/signing-key" REPET_ERASURE_LEDGER_DIR="$root/independent-ledger"
printf 'AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=\n' > "$REPET_BACKUP_SIGNING_KEY_FILE"
export PATH="$root/bin:$PATH"
export REPET_DB_ADMIN_PASSWORD=rehearsal-admin REPET_DB_RUNTIME_PASSWORD=rehearsal-runtime
export REPET_DB_MIGRATE_PASSWORD=rehearsal-migrate REPET_DB_BACKUP_PASSWORD=rehearsal-backup
export REPET_DB_RESTORE_PASSWORD=rehearsal-restore
unset REPET_DB_ADMIN_PASSWORD_FILE REPET_DB_MIGRATE_PASSWORD_FILE REPET_DB_RUNTIME_PASSWORD_FILE \
  REPET_DB_BACKUP_PASSWORD_FILE REPET_DB_RESTORE_PASSWORD_FILE REPET_NATIVE_CONTAINER
if [ "$use_docker" = 1 ] && [ "${REPET_TEST_PG_TCP:-0}" = 1 ]; then
  echo 'Choose either Docker or native loopback' >&2
  exit 2
fi
if [ "$use_docker" = 1 ]; then
  container="$("$REPET_NATIVE_DOCKER" run -d --rm -p 127.0.0.1::5432 \
    -e POSTGRES_PASSWORD=rehearsal-admin -e POSTGRES_USER=repet -e POSTGRES_DB=repet \
    --mount "type=bind,src=$repo/deploy/postgres,dst=/opt/repet/postgres,readonly" postgres:16-alpine)"
  export REPET_NATIVE_CONTAINER="$container"
  address="$("$REPET_NATIVE_DOCKER" port "$container" 5432/tcp)"
  export DATABASE_URL="postgres://repet:rehearsal-admin@$address/repet?sslmode=disable"
  export REPET_NATIVE_MAINTENANCE_DSN="postgres://repet_migrate:rehearsal-migrate@$address/repet?sslmode=disable"
  REPET_TEST_PG_BIN="$root/pg-bin"
  mkdir "$REPET_TEST_PG_BIN"
  for tool in psql createdb pg_dump pg_restore; do
    cat > "$REPET_TEST_PG_BIN/$tool" <<'SH'
#!/bin/sh
case "$PGUSER" in
  repet) PGPASSWORD=rehearsal-admin ;;
  repet_migrate) PGPASSWORD=rehearsal-migrate ;;
  repet_backup) PGPASSWORD=rehearsal-backup ;;
  repet_restore) PGPASSWORD=rehearsal-restore ;;
  repet_runtime) PGPASSWORD=rehearsal-runtime ;;
  *) exit 2 ;;
esac
export PGPASSWORD
exec "$REPET_NATIVE_DOCKER" exec -i -u postgres -e PGPASSWORD -e PGDATABASE=repet -e "PGOPTIONS=${PGOPTIONS:-}" \
  "$REPET_NATIVE_CONTAINER" "${0##*/}" -U "$PGUSER" -h 127.0.0.1 "$@"
SH
    chmod 700 "$REPET_TEST_PG_BIN/$tool"
  done
  attempt=0
  until "$REPET_TEST_PG_BIN/psql" -X -w -qAt -c 'select 1' >/dev/null 2>&1; do
    attempt=$((attempt + 1)); test "$attempt" -lt 30 || exit 1
    sleep 1
  done
elif [ "${REPET_TEST_PG_TCP:-0}" = 1 ]; then
  # Temporary authenticated cluster for environments without filesystem sockets.
  PGHOST=127.0.0.1
  PGPORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  export PGHOST PGPORT
  REPET_DB_ADMIN_PASSWORD=$(openssl rand -hex 24)
  REPET_DB_MIGRATE_PASSWORD=$(openssl rand -hex 24)
  REPET_DB_BACKUP_PASSWORD=$(openssl rand -hex 24)
  REPET_DB_RESTORE_PASSWORD=$(openssl rand -hex 24)
  REPET_DB_RUNTIME_PASSWORD=$(openssl rand -hex 24)
  printf '%s\n' "$REPET_DB_ADMIN_PASSWORD" > "$root/bootstrap"
  for pair in "repet:$REPET_DB_ADMIN_PASSWORD" "repet_migrate:$REPET_DB_MIGRATE_PASSWORD" \
    "repet_runtime:$REPET_DB_RUNTIME_PASSWORD" "repet_backup:$REPET_DB_BACKUP_PASSWORD" "repet_restore:$REPET_DB_RESTORE_PASSWORD"; do
    printf '%s:%s:*:%s\n' "$PGHOST" "$PGPORT" "$pair" >> "$PGPASSFILE"
  done
  "$REPET_TEST_PG_BIN/initdb" -D "$root/db" -U repet --auth=scram-sha-256 --pwfile="$root/bootstrap" --no-locale -E UTF8 > "$root/init.log"
  rm "$root/bootstrap"
  "$REPET_TEST_PG_BIN/pg_ctl" -D "$root/db" -l "$root/postgres.log" \
    -o "-h 127.0.0.1 -c unix_socket_directories='' -p $PGPORT" -w start
  started=1
  "$REPET_TEST_PG_BIN/createdb" repet
  export DATABASE_URL="postgres://repet:$REPET_DB_ADMIN_PASSWORD@127.0.0.1:$PGPORT/repet?sslmode=disable"
  export REPET_NATIVE_MAINTENANCE_DSN="postgres://repet_migrate:$REPET_DB_MIGRATE_PASSWORD@127.0.0.1:$PGPORT/repet?sslmode=disable"
else
  export DATABASE_URL="host='$PGHOST' port=$PGPORT user=repet dbname=repet sslmode=disable"
  export REPET_NATIVE_MAINTENANCE_DSN="host='$PGHOST' port=$PGPORT user=repet_migrate dbname=repet sslmode=disable"
  "$REPET_TEST_PG_BIN/initdb" -D "$root/db" -A trust -U repet --no-locale -E UTF8 > "$root/init.log"
  "$REPET_TEST_PG_BIN/pg_ctl" -D "$root/db" -l "$root/postgres.log" \
    -o "-c listen_addresses='' -c unix_socket_directories='$PGHOST' -p $PGPORT" -w start
  started=1
  "$REPET_TEST_PG_BIN/createdb" repet
fi
export REPET_TEST_PG_BIN
mkdir -p "$root/legacy/migrations"
for migration in services/core/migrations/00[0-3]*.up.sql services/core/migrations/004[0-3]*.up.sql; do
  cp "$migration" "$root/legacy/migrations/"
done
(cd "$root/legacy" && APP_ENV=development REQUIRE_EMAIL_VERIFICATION=false "$root/bin/api" -migrate-only)

sql() { "$REPET_TEST_PG_BIN/psql" -X -w -v ON_ERROR_STOP=1 -qAt "$@"; }
sql -c "create table rehearsal_canary as select 'snapshot'::text as value"
sql -c 'create schema unrelated; create table unrelated.canary(value text)'
if [ "$use_docker" = 1 ]; then
  "$REPET_NATIVE_DOCKER" exec -i -u postgres -e PGHOST=127.0.0.1 -e PGUSER -e PGDATABASE \
    -e REPET_DB_ADMIN_PASSWORD -e REPET_DB_RUNTIME_PASSWORD -e REPET_DB_MIGRATE_PASSWORD \
    -e REPET_DB_BACKUP_PASSWORD -e REPET_DB_RESTORE_PASSWORD "$container" sh /opt/repet/postgres/setup.sh
else
  PATH="$REPET_TEST_PG_BIN:$PATH" sh deploy/postgres/setup.sh
fi
(cd services/core && APP_ENV=development REQUIRE_EMAIL_VERIFICATION=false DATABASE_MIGRATIONS_EXTERNAL=true \
  DATABASE_URL="$REPET_NATIVE_MAINTENANCE_DSN" "$root/bin/api" -migrate-only)
test "$(PGUSER=repet_runtime sql -c 'select value from rehearsal_canary')" = snapshot
test "$(PGUSER=repet_runtime sql -c "select exists(select from schema_migrations where version='0053_assignment_file_source_hash')")" = t
denied() (
  role="$1"
  query="$2"
  if PGUSER="$role" sql -v VERBOSITY=verbose -c "begin; $query; rollback" > "$root/denied.log" 2>&1; then
    printf 'Unexpected permission for %s\n' "$role" >&2
    exit 1
  fi
  grep -q '42501' "$root/denied.log"
)
denied repet_runtime "insert into guardian_chat_grants default values"
PGUSER=repet_runtime sql -c "select id from guardian_chat_grants for share" > /dev/null

denied repet_runtime 'alter table unrelated.canary add column extra text'
denied repet_runtime 'create table public.canary(value text)'
denied repet_runtime 'delete from schema_migrations'
denied repet_runtime 'grant repet_migrate to repet_runtime'
denied repet_runtime 'select pg_reload_conf()'
denied repet_backup 'delete from rehearsal_canary'
# Use the dedicated app database for the backup and restore rehearsal.
PGUSER=repet sql -c 'drop table unrelated.canary; drop schema unrelated'
oid() { sql -d postgres -c "select oid from pg_database where datname='repet' and datallowconn"; }
object_key() { printf '%s\n' "$1" | shasum -a 256 | awk '{print $1}'; }
save_pdf() {
  key="$(object_key "$1")"
  printf '%s\n' "$1" > "$root/private/objects/$key"
  sql -v key="$key" -v bytes="$(wc -c < "$root/private/objects/$key")" <<'SQL'
INSERT INTO pdf_imports (organization_id,author_id,filename,source_key,sha256,source_bytes,
 rights_status,license,source_label,request_id,request_hash,status)
SELECT organization_id,id,'fixture.pdf',:'key',:'key',:'bytes','own','','synthetic',gen_random_uuid(),:'key','queued'
FROM users WHERE email='restore-fixture@example.test';
SQL
}
pair() {
  test "$(sql -c 'select value from rehearsal_canary')" = "$1"
  key="$(object_key "$1")"
  test "$(sql -c 'select source_key from pdf_imports')" = "$key"
  test "$(cat "$root/private/objects/$key")" = "$1"
  test "$(cat "$root/services")" = "$(printf 'api\nweb\nproxy')"
  test ! -e "$root/backups/.maintenance.lock"
}
cd "$root"
printf 'api\nweb\nproxy\n' > "$root/services"
sql -c "insert into users (id,organization_id,email,display_name,role) values
 (gen_random_uuid(),'00000000-0000-4000-8000-000000000001','restore-fixture@example.test','Restore fixture','tutor'),
 ('00000000-0000-4000-8000-000000000099','00000000-0000-4000-8000-000000000001','erasure-fixture@example.test','Erasure fixture','student')"
audit_org=00000000-0000-4000-8000-000000000001
audit_invitation=00000000-0000-4000-8000-000000000098
sql <<'SQL'
insert into organizations(id,name) values ('00000000-0000-4000-8000-000000000097','Other fixture organization');
insert into invitations(id, organization_id, tutor_id, student_email, token_hash, status, expires_at)
select '00000000-0000-4000-8000-000000000098',organization_id,id,'erasure-fixture@example.test',
       'native-restore-fixture','pending',now() + interval '1 day'
from users where email='restore-fixture@example.test';
insert into audit_events(id,organization_id,actor_id,action,resource_type,resource_id,metadata,created_at)
select gen_random_uuid(), fixture.org, i.tutor_id, fixture.action, fixture.resource, i.id,
       '{"student_email":"erasure-fixture@example.test","source":"fixture"}','2026-01-01T00:00:00Z'
from invitations i
cross join (values
 ('00000000-0000-4000-8000-000000000001'::uuid,'invitation.created','invitation'),
 ('00000000-0000-4000-8000-000000000001'::uuid,'invitation.accepted','invitation'),
 ('00000000-0000-4000-8000-000000000001'::uuid,'invitation.created','other'),
 ('00000000-0000-4000-8000-000000000097'::uuid,'invitation.created','invitation')
) as fixture(org,action,resource)
where i.id='00000000-0000-4000-8000-000000000098';
SQL
preview_audit() {
  sql -v organization="$audit_org" < "$repo/scripts/privacy/invitation-audit-preview.sql"
}
clean_audit() {
  sql -v organization="$audit_org" -v expected_batch="$1" < "$repo/scripts/privacy/invitation-audit-rehearsal.sql"
}
historical_contact() {
  sql -c "select
    (select count(*) from invitations where id='$audit_invitation' and student_email='erasure-fixture@example.test'),
    (select count(*) from audit_events where organization_id='$audit_org' and resource_id='$audit_invitation'
     and action='invitation.created' and resource_type='invitation' and metadata ? 'student_email')"
}
test "$(historical_contact)" = '1|1'
case "$(preview_audit)" in 00*'|1|2') ;; *) exit 1 ;; esac
audit_identity="$(sql -c "select id,organization_id,actor_id,resource_id,created_at,metadata->>'source' from audit_events
  where organization_id='$audit_org' and resource_id='$audit_invitation' and action='invitation.created' and resource_type='invitation'")"
save_pdf snapshot
sh scripts/server-backup.sh
set -- backups/*/
test "$#" = 1
bundle="$1"
pair snapshot

mv "$root/private/objects/$(object_key snapshot)" "$root/snapshot-object"
sh scripts/server-backup.sh
for missing in backups/*/; do
  if [ "$missing" != "$bundle" ]; then mv "$missing" "$root/missing-object"; fi
done
test -f "$root/missing-object/manifest.json"
sql -c 'delete from pdf_imports'
sql -c "update rehearsal_canary set value='current'"
save_pdf current
before="$(oid)"
test -n "$before"
cp -R "$bundle" "$root/corrupt"
printf 'unexpected extra bytes\n' >> "$root/corrupt/objects.tar.gz"
if sh scripts/server-restore.sh corrupt --confirm-replace-data; then
  echo 'Corrupted backup was accepted' >&2
  exit 1
fi
test "$(oid)" = "$before"
pair current

if sh scripts/server-restore.sh missing-object --confirm-replace-data > "$root/missing.log" 2>&1; then
  echo 'Backup with a missing referenced PDF was accepted' >&2
  exit 1
fi
grep -q 'missing staged PDF source object' "$root/missing.log"
test "$(oid)" = "$before"
pair current

if REPET_NATIVE_FAIL_START=proxy sh scripts/server-restore.sh "$bundle" --confirm-replace-data; then
  echo 'Simulated start failure did not trigger rollback' >&2
  exit 1
fi
test "$(oid)" = "$before"
pair current
test -e "$root/start-failed"
grep -q '^rolled_back=true$' "$root"/backups/restore-*.log

sql -c "insert into account_deletion_requests(user_id) values ('00000000-0000-4000-8000-000000000099')"
printf '%044d\n' 0 > "$root/invalid-signing-key"
if REPET_BACKUP_SIGNING_KEY_FILE="$root/invalid-signing-key" sh scripts/server-backup-privacy.sh \
  process 00000000-0000-4000-8000-000000000099 rehearsal-v1 --confirm-approved-deletion; then
  echo 'Account was processed with an invalid ledger signing key' >&2
  exit 1
fi
test "$(sql -c "select count(*) from users where email='erasure-fixture@example.test'")" = 1
test "$(sql -c 'select count(*) from account_erasures')" = 0
sh scripts/server-backup-privacy.sh process 00000000-0000-4000-8000-000000000099 rehearsal-v1 --confirm-approved-deletion
set -- "$REPET_ERASURE_LEDGER_DIR"/*.json
test "$#" = 1
REPET_RESTORE_ERASURE_LEDGER_FILE="$1"
export REPET_RESTORE_ERASURE_LEDGER_FILE
# Simulate an independent ledger outliving the live tombstone.
sql -c "delete from account_erasures where user_id='00000000-0000-4000-8000-000000000099'"
sed 's/rehearsal-v1/rehearsal-v2/' "$REPET_RESTORE_ERASURE_LEDGER_FILE" > "$root/tampered-ledger.json"
if REPET_RESTORE_ERASURE_LEDGER_FILE="$root/tampered-ledger.json" sh scripts/server-restore.sh "$bundle" --confirm-replace-data; then
  echo 'Backup was activated with an invalid deletion ledger' >&2
  exit 1
fi
test "$(oid)" = "$before"
pair current

# The restore IDs include a distinct process ID, even when run in the same second.
sh scripts/server-restore.sh "$bundle" --confirm-replace-data
active="$(oid)"
test -n "$active"
test "$active" != "$before"
test "$(sql -d postgres -c "select count(*) from pg_database where oid=$before and not datallowconn and datname like 'repet_before_%'")" = 1
test "$(cat "$root"/private/.before-*/"$(object_key current)")" = current
pair snapshot
test "$(sql -c "select count(*) from users where email='erasure-fixture@example.test'")" = 0
test "$(sql -c "select count(*) from account_erasures where user_id='00000000-0000-4000-8000-000000000099' and policy_version='rehearsal-v1'")" = 1
test "$(historical_contact)" = '0|1'
# Capture a second old-format backup after the deletion ledger and migrations were recorded.
sh scripts/server-backup.sh
applied_bundle=
for candidate in backups/*/; do
  if [ "$candidate" != "$bundle" ]; then applied_bundle="$candidate"; fi
done
test -n "$applied_bundle"
assert_clean_audit() {
  test "$(clean_audit 2)" = '1|0|f'
  test "$(historical_contact)" = '0|1'
  test "$(clean_audit 1)" = '1|1|t'
  test "$(clean_audit 0)" = '0|0|t'
  test "$(historical_contact)" = '0|0'
  test "$(sql -c "select count(*) from audit_events where resource_id='$audit_invitation' and metadata ? 'student_email'")" = 3
  test "$(sql -c "select id,organization_id,actor_id,resource_id,created_at,metadata->>'source' from audit_events
    where organization_id='$audit_org' and resource_id='$audit_invitation' and action='invitation.created' and resource_type='invitation'")" = "$audit_identity"
}
assert_clean_audit
for legacy_bundle in "$applied_bundle" "$bundle"; do
  REPET_NATIVE_LEGACY_AUDIT_REHEARSAL=1 sh scripts/server-restore.sh "$legacy_bundle" --confirm-replace-data
  test "$(historical_contact)" = '0|0'
  test "$(sql -c "select count(*) from account_erasures where user_id='00000000-0000-4000-8000-000000000099' and policy_version='rehearsal-v1'")" = 1
  test "$(sql -c "select count(*) from audit_events where resource_id='$audit_invitation' and metadata ? 'student_email'")" = 3
done
printf 'PASS: signed restore, independent erasure replay and scoped legacy invitation audit rehearsal\n'
