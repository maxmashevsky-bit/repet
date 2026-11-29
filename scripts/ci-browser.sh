#!/bin/sh
# Use a separate loopback PostgreSQL database and Mailpit instance.
set -eu
umask 077
cd "$(dirname "$0")/.."
repo=$PWD
: "${REPET_E2E_AUTH_DATABASE_URL:?Set the isolated PostgreSQL URI}"
: "${REPET_PLAYWRIGHT_MODULE:?Set the installed Playwright module path}"
node --input-type=module -e '
  const db = new URL(process.env.REPET_E2E_AUTH_DATABASE_URL);
  if (!["postgres:", "postgresql:"].includes(db.protocol) || db.hostname !== "127.0.0.1" || db.pathname !== "/repet_integration_preview" || db.search !== "?sslmode=disable") process.exit(1);
'
mkdir -p tmp/ci-browser-logs
logs="$repo/tmp/ci-browser-logs"
work=$(mktemp -d "$repo/tmp/ci-browser.XXXXXX")
workers=
finish() {
  for pid in $workers; do kill "$pid" 2>/dev/null || :; done
  for pid in $workers; do wait "$pid" || :; done
  rm -rf "$work"
}
trap finish EXIT
trap 'exit 130' INT TERM

export REPET_E2E_URL=http://127.0.0.1:3100
export REPET_MAIL_E2E_URL=$REPET_E2E_URL
export REPET_MAILPIT_URL=http://127.0.0.1:8025
export REPET_E2E_TEST_DATABASE_URL=$REPET_E2E_AUTH_DATABASE_URL
export REPET_E2E_API_BIN="$work/api"
export API_INTERNAL_URL=http://127.0.0.1:8180
export HTML_PREVIEW_PUBLIC_URL=http://localhost:8181
export DATABASE_URL=$REPET_E2E_AUTH_DATABASE_URL
export HTTP_ADDR=127.0.0.1:8180 HTML_PREVIEW_ADDR=127.0.0.1:8181
export PDF_WORKER_ADDR=127.0.0.1:8192 PDF_EXTRACTOR_URL=http://127.0.0.1:8192
export OBJECT_STORAGE_PATH="$work/objects"
export SMTP_ADDR=127.0.0.1:1025 SMTP_FROM=no-reply@repet.test
export APP_ENV=development APP_PUBLIC_URL=$REPET_E2E_URL CORS_ALLOWED_ORIGINS=$REPET_E2E_URL
export REQUIRE_EMAIL_VERIFICATION=true DEV_AUTH_ENABLED=false COOKIE_SECURE=false
export RATE_LIMIT_REGISTER_IP_PER_HOUR=120 RATE_LIMIT_REGISTER_TOTAL_PER_HOUR=120
mkdir -p "$OBJECT_STORAGE_PATH"
go -C services/core build -buildvcs=false -o "$work/api" ./cmd/api
go -C services/core build -buildvcs=false -o "$work/pdf-extractor" ./cmd/pdf-extractor
REPET_TEST_PDF=$(python3 scripts/create-pdf-test-fixture.py)
export REPET_TEST_PDF
"$work/pdf-extractor" > "$logs/pdf.log" 2>&1 &
workers="$workers $!"
(cd services/core && exec "$work/api") > "$logs/api.log" 2>&1 &
workers="$workers $!"
(cd apps/web && pnpm exec next build --webpack) > "$logs/build.log" 2>&1
cp -R apps/web/.next/static apps/web/.next/standalone/.next/
cp -R apps/web/public apps/web/.next/standalone/
(cd apps/web/.next/standalone && HOSTNAME=127.0.0.1 PORT=3100 exec node server.js) > "$logs/web.log" 2>&1 &
workers="$workers $!"

attempt=0
until curl -fsS "$API_INTERNAL_URL/readyz" >/dev/null && curl -fsS "$REPET_E2E_URL/login" >/dev/null && curl -fsS "$REPET_MAILPIT_URL/api/v1/messages" >/dev/null; do
  attempt=$((attempt+1))
  test "$attempt" -lt 40
  sleep 1
done

if [ "$#" -eq 0 ]; then set -- apps/web/tests/*.e2e.mjs; fi
result=0
node --test --test-concurrency=1 --test-reporter=tap "$@" > "$logs/results.tap" 2>&1 || result=$?
cat "$logs/results.tap"
exit "$result"
