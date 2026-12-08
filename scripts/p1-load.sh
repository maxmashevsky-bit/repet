#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")/.."
mkdir -p tmp
root=$(mktemp -d "$PWD/tmp/l.XXXXXX")
pg_port=${REPET_P1_DB_PORT:-55862}
api_port=${REPET_P1_API_PORT:-8186}
second_port=${REPET_P1_SECOND_API_PORT:-}
worker_port=${REPET_P1_PDF_WORKER_PORT:-}
pg_bin=${REPET_P1_PG_BIN:-$(pg_config --bindir)}
pg_started=0
api_pid=
second_pid=
cleanup() {
  if [ -n "$second_pid" ]; then kill "$second_pid" 2>/dev/null || :; wait "$second_pid" || :; fi
  if [ -n "$api_pid" ]; then kill "$api_pid" 2>/dev/null || :; wait "$api_pid" || :; fi
  if [ "$pg_started" = 1 ]; then "$pg_bin/pg_ctl" -D "$root/db" -m fast -w stop >&2 || :; fi
}
trap cleanup EXIT
trap 'exit 130' HUP INT TERM
for port in "$pg_port" "$api_port" ${second_port:+"$second_port"} ${worker_port:+"$worker_port"}; do
  case "$port" in ''|*[!0-9]*) exit 2;; esac
  test "$port" -ge 1024 && test "$port" -le 65534
done
node -e '
  const net = require("node:net");
  const ports = process.argv.slice(1).map(Number).flatMap(port => [port, port + 1]);
  if (new Set(ports).size !== ports.length) throw new Error("API and preview ports overlap");
  for (const port of ports) net.createServer().listen(port, "127.0.0.1").once("listening", function () { this.close(); });
' "$api_port" ${second_port:+"$second_port"}
printf 'Local evidence directory: %s\n' "$root" >&2
go -C services/core build -buildvcs=false -trimpath -o "$root/api" ./cmd/api
"$pg_bin/initdb" -D "$root/db" -U repet_load -A trust --no-locale -E UTF8 > "$root/initdb.log"
start_pg() {
  "$pg_bin/pg_ctl" -D "$root/db" -l "$root/postgres.log" \
    -o "-c listen_addresses='' -c unix_socket_directories='$root' -c unix_socket_permissions=0700 -c shared_preload_libraries=pg_stat_statements -p $pg_port" -w start >&2
  pg_started=1
}
start_pg
dsn="host='$root' port=$pg_port user=repet_load dbname=repet_p1_load sslmode=disable"
env -i PATH="$PATH" "$pg_bin/createdb" -h "$root" -p "$pg_port" -U repet_load repet_p1_load
env -i PATH="$PATH" "$pg_bin/psql" "$dsn" -Xq -v ON_ERROR_STOP=1 -c 'create extension pg_stat_statements'
set --
if [ -n "${REPET_P1_PROFILE_PORT:-}" ]; then
  set -- -diagnostics-addr "127.0.0.1:$REPET_P1_PROFILE_PORT" -profile-contention
fi
start_api() {
  port=$1
  shift
  cd services/core
  extractor=
  if [ -n "$worker_port" ]; then extractor="http://127.0.0.1:$worker_port"; fi
  exec env -i PATH="$PATH" APP_ENV=development DEV_AUTH_ENABLED=false REQUIRE_EMAIL_VERIFICATION=false \
    DATABASE_URL="$dsn" OBJECT_STORAGE_PATH="$root/objects" PDF_EXTRACTOR_URL="$extractor" HTTP_ADDR="127.0.0.1:$port" \
    HTML_PREVIEW_ADDR="127.0.0.1:$((port+1))" "$root/api" "$@"
}
start_api "$api_port" "$@" > "$root/api.log" 2>&1 &
api_pid=$!
if [ -n "$second_port" ]; then
  start_api "$second_port" > "$root/api-second.log" 2>&1 &
  second_pid=$!
fi
attempt=0
until curl -fsS --noproxy '*' --max-time 1 "http://127.0.0.1:$api_port/readyz" >/dev/null 2>&1; do
  kill -0 "$api_pid"
  attempt=$((attempt+1))
  test "$attempt" -lt 45
  sleep 1
done
if [ -n "$second_port" ]; then
  attempt=0
  until curl -fsS --noproxy '*' --max-time 1 "http://127.0.0.1:$second_port/readyz" >/dev/null 2>&1; do
    kill -0 "$second_pid"
    attempt=$((attempt+1))
    test "$attempt" -lt 45
    sleep 1
  done
fi
profile_pid=
if [ -n "${REPET_P1_PROFILE_PORT:-}" ]; then
  (
    diagnostics="http://127.0.0.1:$REPET_P1_PROFILE_PORT/debug/pprof"
    curl -fSs --noproxy '*' --max-time 25 "$diagnostics/profile?seconds=12" > "$root/cpu.pprof"
    for profile in heap goroutine mutex block; do
      curl -fSs --noproxy '*' --max-time 5 "$diagnostics/$profile" > "$root/$profile.pprof"
    done
  ) &
  profile_pid=$!
fi
status=0
REPET_P1_BASE="http://127.0.0.1:$api_port" REPET_P1_TEST_DSN="$dsn" REPET_P1_PSQL="$pg_bin/psql" \
  REPET_P1_API_PID="$api_pid" REPET_P1_RUN_DIR="$root" node scripts/p1-load.mjs || status=$?
if [ -n "$profile_pid" ]; then wait "$profile_pid"; fi
if [ "${REPET_P1_SQL_AUDIT:-0}" = 1 ]; then
  env -i PATH="$PATH" "$pg_bin/psql" "$dsn" -X -v ON_ERROR_STOP=1 -f scripts/p1-db-audit.sql > "$root/database-audit.txt"
fi
if [ "$status" = 0 ] && [ "${REPET_P1_MODE:-smoke}" = recovery ]; then
  (
    set -eu
    ready="http://127.0.0.1:$api_port/readyz"
    before=$(node -p 'Date.now()')
    "$pg_bin/pg_ctl" -D "$root/db" -m fast -w stop >&2
    test "$(curl -sS --noproxy '*' --max-time 3 -o /dev/null -w '%{http_code}' "$ready")" = 500
    start_pg
    for attempt in 1 2 3 4 5; do
      if curl -fsS --noproxy '*' --max-time 2 "$ready" >/dev/null 2>&1; then break; fi
      sleep 1
    done
    curl -fsS --noproxy '*' --max-time 2 "$ready" >/dev/null
    after=$(node -p 'Date.now()')
    printf 'readiness returned after PostgreSQL stop/start in %d ms\n' "$((after-before))"
  ) > "$root/recovery.txt"
  before=$(node -p 'Date.now()')
  kill "$api_pid"
  wait "$api_pid"
  api_pid=
  start_api "$api_port" "$@" >> "$root/api.log" 2>&1 &
  api_pid=$!
  attempt=0
  until curl -fsS --noproxy '*' --max-time 1 "http://127.0.0.1:$api_port/readyz" >/dev/null 2>&1; do
    kill -0 "$api_pid"
    attempt=$((attempt+1))
    test "$attempt" -lt 20
    sleep 1
  done
  after=$(node -p 'Date.now()')
  printf 'readiness returned after API restart in %d ms\n' "$((after-before))" >> "$root/recovery.txt"
fi
exit "$status"
