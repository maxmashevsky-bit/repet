#!/bin/sh
set -eu
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
source=${2:-$repo}
version=${1:?Set a SemVer tag}
printf '%s\n' "$version" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
prefix="repet-release-smoke-$(date +%s)-$$"
net="$prefix-net"
previous=${REPET_RELEASE_PREVIOUS_API:-}
if [ -n "$previous" ]; then
  printf '%s\n' "$previous" | grep -Eq '^[a-z0-9][A-Za-z0-9/._:@-]+$'
fi
trap 'docker rm -f "$prefix-proxy" "$prefix-web" "$prefix-api" "$prefix-previous" "$prefix-pdf" "$prefix-db" >/dev/null 2>&1 || :; docker network rm "$net" >/dev/null 2>&1 || :' EXIT
trap 'exit 130' HUP INT TERM
image() {
  reference="repet-$1:$version"
  if [ -z "${REPET_RELEASE_VERIFIED_MANIFESTS:-}" ]; then
    printf '%s\n' "$reference"
    return
  fi
  expected=$(jq -er '.config.digest | select(test("^sha256:[a-f0-9]{64}$"))' \
    "$REPET_RELEASE_VERIFIED_MANIFESTS/$1.manifest.json") || return 1
  local_id=$(docker image inspect --format '{{.Id}}' "$reference") || return 1
  # The local image ID may be a manifest digest on the containerd image store.
  # Verify the config of the immutable image we will actually run.
  manifest=$(skopeo inspect --raw "docker-daemon:$local_id") || return 1
  actual=$(printf '%s\n' "$manifest" | jq -er '.config.digest') || return 1
  if [ "$actual" != "$expected" ]; then
    printf 'Loaded image config does not match the scan for %s\n' "$reference" >&2
    return 1
  fi
  printf '%s\n' "$local_id"
}
check_bot_configuration() {
  bot_image=$(image "$1")
  if bot_log=$(docker run --rm --network none "$bot_image" 2>&1); then
    printf '%s\n' "$1 accepted missing configuration" >&2
    exit 1
  fi
  if ! printf '%s\n' "$bot_log" | grep -Fq "$2"; then
    printf '%s\n' "$bot_log" >&2
    return 1
  fi
  printf '%s\n' "$1 image started and rejected missing configuration"
}
check_bot_configuration telegram-bot 'TELEGRAM_BRIDGE_CHAT_ID must be a positive private chat ID'
check_bot_configuration learning-telegram-bot 'LEARNING_TELEGRAM_BOT_USERNAME and credential files are required'
check_bot_configuration learning-vk-bot 'LEARNING_VK_GROUP_ID and credential files are required'
postgres_image=$(image postgres)
api_image=$(image api)
pdf_image=$(image pdf-extractor)
web_image=$(image web)
proxy_image=$(image proxy)
docker network create --internal "$net" >/dev/null
# No bindings to the host and no production configuration are used.
docker run -d --name "$prefix-db" --network "$net" --network-alias postgres \
  --tmpfs /var/lib/postgresql/data -e POSTGRES_PASSWORD=smoke-bootstrap -e POSTGRES_DB=repet_release_smoke \
  "$postgres_image" >/dev/null
count=0
until docker exec "$prefix-db" pg_isready -h 127.0.0.1 -U postgres -d repet_release_smoke >/dev/null 2>&1; do
  count=$((count+1)); test "$count" -lt 45; sleep 1
done
admin_dsn=postgres://postgres:smoke-bootstrap@postgres:5432/repet_release_smoke?sslmode=disable
if [ -n "$previous" ]; then
  docker run --rm --network "$net" -e DATABASE_URL="$admin_dsn" "$previous" /app/api -migrate-only
  docker exec "$prefix-db" psql -U postgres -d repet_release_smoke -v ON_ERROR_STOP=1 \
    -c 'create table release_canary (marker text primary key)' -c "insert into release_canary values ('before-upgrade')" >/dev/null
fi
docker run --rm --network "$net" --entrypoint sh \
  -v "$source/deploy/postgres:/opt/repet/postgres:ro" \
  -e PGHOST=postgres -e PGDATABASE=repet_release_smoke -e PGUSER=postgres \
  -e REPET_DB_ADMIN_PASSWORD=smoke-bootstrap -e REPET_DB_MIGRATE_PASSWORD=smoke-migrate \
  -e REPET_DB_RUNTIME_PASSWORD=smoke-runtime -e REPET_DB_BACKUP_PASSWORD=smoke-backup \
  -e REPET_DB_RESTORE_PASSWORD=smoke-restore "$postgres_image" /opt/repet/postgres/setup.sh
runtime_dsn='postgres://repet_runtime:smoke-runtime@postgres:5432/repet_release_smoke?sslmode=disable&search_path=public'
migrate_dsn='postgres://repet_migrate:smoke-migrate@postgres:5432/repet_release_smoke?sslmode=disable&search_path=public'
docker run --rm --network "$net" -e DATABASE_URL="$migrate_dsn" \
  -e DATABASE_MIGRATIONS_EXTERNAL=true "$api_image" /app/api -migrate-only
docker run -d --name "$prefix-pdf" --network "$net" --network-alias pdf-extractor \
  "$pdf_image" >/dev/null
docker run -d --name "$prefix-api" --network "$net" --network-alias api \
  -e DATABASE_URL="$runtime_dsn" -e DATABASE_MIGRATIONS_EXTERNAL=true -e PDF_EXTRACTOR_URL=http://pdf-extractor:8092 \
  -e OBJECT_STORAGE_PATH=/private/objects \
  -e REQUIRE_EMAIL_VERIFICATION=false "$api_image" >/dev/null
docker run -d --name "$prefix-web" --network "$net" --network-alias web \
  -e HOSTNAME=0.0.0.0 -e PORT=3000 "$web_image" >/dev/null
docker run -d --name "$prefix-proxy" --network "$net" --entrypoint caddy \
  "$proxy_image" reverse-proxy --from http://:8082 --to http://web:3000 >/dev/null
count=0
until docker exec "$prefix-api" wget -q -O /dev/null http://127.0.0.1:8080/readyz 2>/dev/null &&
  docker exec "$prefix-pdf" wget -q -O /dev/null http://127.0.0.1:8092/healthz 2>/dev/null &&
  docker exec "$prefix-proxy" wget -q -O /dev/null http://127.0.0.1:8082/login 2>/dev/null; do
  count=$((count+1))
  if [ "$count" -ge 45 ]; then
    docker logs "$prefix-api" >&2 || :
    docker logs "$prefix-web" >&2 || :
    docker logs "$prefix-pdf" >&2 || :
    docker logs "$prefix-proxy" >&2 || :
    exit 1
  fi
  sleep 1
done
docker exec "$prefix-api" wget -q -O - http://127.0.0.1:8080/healthz
metrics=$(docker exec "$prefix-api" wget -q -O - http://127.0.0.1:8080/metrics)
printf '%s\n' "$metrics" | grep -qx 'repet_postgres_up 1'
if response=$(docker exec "$prefix-proxy" wget -S -O /dev/null http://127.0.0.1:8082/api/v1/dashboard 2>&1); then
  printf '%s\n' 'Anonymous dashboard request unexpectedly succeeded' >&2
  exit 1
fi
printf '%s\n' "$response" | grep -Eq 'HTTP/[0-9.]+ 401'
printf 'Proxy reached Next.js and the API denied the anonymous dashboard request\n'
if [ -n "$previous" ]; then
  test "$(docker exec "$prefix-db" psql -U postgres -d repet_release_smoke -At -c 'select marker from release_canary')" = before-upgrade
  docker run --rm --network "$net" -e DATABASE_URL="$admin_dsn" "$previous" /app/api -migrate-only
  docker run -d --name "$prefix-previous" --network "$net" \
    -e DATABASE_URL="$admin_dsn" -e REQUIRE_EMAIL_VERIFICATION=false "$previous" >/dev/null
  count=0
  until docker exec "$prefix-previous" wget -q -O /dev/null http://127.0.0.1:8080/readyz 2>/dev/null; do
    count=$((count+1))
    if [ "$count" -ge 30 ]; then docker logs "$prefix-previous" >&2 || :; exit 1; fi
    sleep 1
  done
  printf 'Previous API passed readiness on the upgraded schema\n'
fi
printf 'Release smoke passed for %s\n' "$version"
