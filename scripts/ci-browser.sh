#!/bin/sh
# Use a separate loopback PostgreSQL database and Mailpit instance.
set -eu
umask 077
cd "$(dirname "$0")/.."
repo=$PWD
suite=web
full_suite=1
database=repet_integration_preview
if [ "${1:-}" = "--telegram" ]; then
  shift
  if [ "$#" -ne 0 ]; then
    printf '%s\n' 'The Telegram suite runs both required browser scenarios.' >&2
    exit 2
  fi
  suite=telegram
  database=repet_e2e_ci_telegram
  set -- apps/web/tests/telegram-buttons.e2e.mjs apps/web/tests/telegram-homework.e2e.mjs
  for scenario in "$@"; do
    if [ ! -f "$scenario" ]; then
      printf 'Required Telegram browser test missing: %s\n' "$scenario" >&2
      exit 1
    fi
  done
elif [ "$#" -eq 0 ]; then
  for required in apps/web/tests/application-form.e2e.mjs apps/web/tests/release-journey.e2e.mjs; do
    if [ ! -f "$required" ]; then
      printf 'Required web browser test missing: %s\n' "$required" >&2
      exit 1
    fi
  done
  for scenario in apps/web/tests/*.e2e.mjs; do
    case "$scenario" in
      apps/web/tests/telegram-*.e2e.mjs) continue ;;
    esac
    set -- "$@" "$scenario"
  done
else
  full_suite=0
fi

: "${REPET_E2E_AUTH_DATABASE_URL:?Set the isolated PostgreSQL URI}"
: "${REPET_PLAYWRIGHT_MODULE:?Set the installed Playwright module path}"
node --input-type=module -e '
  const db = new URL(process.env.REPET_E2E_AUTH_DATABASE_URL);
  if (!["postgres:", "postgresql:"].includes(db.protocol) || db.hostname !== "127.0.0.1" || db.pathname !== "/" + process.argv[1] || db.search !== "?sslmode=disable" || db.hash) process.exit(1);
' "$database"
logs="$repo/tmp/ci-browser-logs/$suite"
mkdir -p "$logs"
work=$(mktemp -d "$repo/tmp/ci-browser.XXXXXX")
workers=
finish() {
  for pid in $workers; do kill "$pid" 2>/dev/null || :; done
  for pid in $workers; do wait "$pid" || :; done
  rm -rf "$work"
}
trap finish EXIT
trap 'exit 130' INT TERM

web=http://127.0.0.1:3100
export REPET_E2E_URL=$web
export COOKIE_SECURE=false
if [ "$suite" = telegram ]; then
  export REPET_E2E_URL=https://127.0.0.1:3143
  export REPET_TELEGRAM_E2E_URL=$REPET_E2E_URL COOKIE_SECURE=true
fi
export REPET_MAIL_E2E_URL=$REPET_E2E_URL
export REPET_MAILPIT_URL=${REPET_CI_MAILPIT_URL:-http://127.0.0.1:8025}
export REPET_E2E_TEST_DATABASE_URL=$REPET_E2E_AUTH_DATABASE_URL
export REPET_E2E_API_BIN="$work/api"
export API_INTERNAL_URL=http://127.0.0.1:8180
export HTML_PREVIEW_PUBLIC_URL=http://localhost:8181
export DATABASE_URL=$REPET_E2E_AUTH_DATABASE_URL
export HTTP_ADDR=127.0.0.1:8180 HTML_PREVIEW_ADDR=127.0.0.1:8181
export PDF_WORKER_ADDR=127.0.0.1:8192 PDF_EXTRACTOR_URL=${REPET_CI_PDF_EXTRACTOR_URL:-http://127.0.0.1:8192}
export OBJECT_STORAGE_PATH="$work/objects"
export SMTP_ADDR=${REPET_CI_SMTP_ADDR:-127.0.0.1:1025} SMTP_FROM=no-reply@repet.test
export APP_ENV=development APP_PUBLIC_URL=$REPET_E2E_URL CORS_ALLOWED_ORIGINS=$REPET_E2E_URL
export REQUIRE_EMAIL_VERIFICATION=true DEV_AUTH_ENABLED=false
export RATE_LIMIT_REGISTER_IP_PER_HOUR=120 RATE_LIMIT_REGISTER_TOTAL_PER_HOUR=120
export TUTOR_APPLICATION_OWNER_EMAIL="qa-ci-$suite-$(openssl rand -hex 8)@example.test"
mkdir -p "$OBJECT_STORAGE_PATH"
go -C services/core build -buildvcs=false -o "$work/api" ./cmd/api
if [ -z "${REPET_CI_PDF_EXTRACTOR_URL:-}" ]; then
  go -C services/core build -buildvcs=false -o "$work/pdf-extractor" ./cmd/pdf-extractor
  "$work/pdf-extractor" > "$logs/pdf.log" 2>&1 &
  workers="$workers $!"
fi
if [ "$suite" = telegram ]; then
  export BOT_INTERNAL_ADDR=127.0.0.1:8182 BOT_INTERNAL_URL=http://127.0.0.1:8182
  export TELEGRAM_BRIDGE_CHAT_ID=9843011 TUTOR_APPLICATION_TELEGRAM_CHAT_ID=9843011
  export TELEGRAM_APPLICATION_ACTIONS=true LEARNING_TELEGRAM_USE_BRIDGE=true
  export LEARNING_TELEGRAM_BOT_USERNAME=RepetCIFixtureBot
  export REPET_TELEGRAM_FIXTURE_PORT=8193 LEARNING_TELEGRAM_BOT_API_URL=http://127.0.0.1:8193
  export LEARNING_TELEGRAM_BOT_TOKEN_FILE="$work/bot-token" TUTOR_APPLICATION_TELEGRAM_TOKEN_FILE="$work/bot-token"
  export TELEGRAM_BRIDGE_SECRET_FILE="$work/bridge" LEARNING_TELEGRAM_LINK_SECRET_FILE="$work/link"
  export AUTH_MFA_KEY_FILE="$work/mfa"
  node --input-type=module -e '
    import { randomBytes } from "node:crypto";
    import { writeFileSync } from "node:fs";
    const key = () => randomBytes(32).toString("base64url");
    const write = (setting, value) => writeFileSync(process.env[setting], value, { mode: 0o600, flag: "wx" });
    write("LEARNING_TELEGRAM_BOT_TOKEN_FILE", "123456:" + key());
    write("TELEGRAM_BRIDGE_SECRET_FILE", key());
    write("LEARNING_TELEGRAM_LINK_SECRET_FILE", key());
    write("AUTH_MFA_KEY_FILE", randomBytes(32).toString("base64"));
  '
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=127.0.0.1 \
    -addext subjectAltName=IP:127.0.0.1 -keyout "$work/tls.key" -out "$work/tls.crt" > "$logs/tls.log" 2>&1
  go -C services/core build -buildvcs=false -o "$work/telegram-bot" ./cmd/telegram-bot
  node scripts/tests/telegram-notifications-fixture.mjs > "$logs/telegram-fixture.log" 2>&1 &
  workers="$workers $!"
  node scripts/tests/https-loopback-proxy.mjs "$REPET_E2E_URL" "$web" "$work/tls.key" "$work/tls.crt" > "$logs/https.log" 2>&1 &
  workers="$workers $!"
else
  REPET_TEST_PDF=$(python3 scripts/create-pdf-test-fixture.py)
  export REPET_TEST_PDF
fi
if [ "${REPET_CI_SPLIT_NOTIFICATION_WORKER:-0}" = 1 ]; then
  (cd services/core && exec "$work/api" -migrate-only) > "$logs/migrations.log" 2>&1
  worker_password=$(openssl rand -hex 24)
  REPET_FIXTURE_WORKER_PASSWORD="$worker_password" psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 \
    -f scripts/tests/notification-worker-role.sql > "$logs/notification-worker-role.log" 2>&1
  notification_dsn=$(REPET_FIXTURE_WORKER_PASSWORD="$worker_password" node --input-type=module -e '
    const url = new URL(process.env.DATABASE_URL);
    url.username = "repet_ci_notifications";
    url.password = process.env.REPET_FIXTURE_WORKER_PASSWORD;
    process.stdout.write(url.href);
  ')
  unset worker_password
  (cd services/core && DATABASE_URL="$notification_dsn" REPET_NOTIFICATION_MODE=worker exec "$work/api") > "$logs/notification-worker.log" 2>&1 &
  notification_worker=$!
  workers="$workers $notification_worker"
  (cd services/core && REPET_NOTIFICATION_MODE=external exec "$work/api") > "$logs/api.log" 2>&1 &
else
  (cd services/core && exec "$work/api") > "$logs/api.log" 2>&1 &
fi
workers="$workers $!"
(cd apps/web && pnpm exec next build --webpack) > "$logs/build.log" 2>&1
cp -R apps/web/.next/static apps/web/.next/standalone/.next/
cp -R apps/web/public apps/web/.next/standalone/
(cd apps/web/.next/standalone && HOSTNAME=127.0.0.1 PORT=3100 exec node server.js) > "$logs/web.log" 2>&1 &
workers="$workers $!"

attempt=0
ready() {
  curl -fsS --max-time 5 "$API_INTERNAL_URL/readyz" >/dev/null &&
    curl -fsS --max-time 5 "$web/login" >/dev/null &&
    curl -fsS --max-time 5 "$PDF_EXTRACTOR_URL/healthz" >/dev/null &&
    curl -fsS --max-time 5 "$REPET_MAILPIT_URL/api/v1/messages" >/dev/null
}
until ready; do
  attempt=$((attempt+1))
  test "$attempt" -lt 40
  sleep 1
done

if [ "$suite" = telegram ]; then
  curl -fsS --max-time 5 --cacert "$work/tls.crt" "$REPET_E2E_URL/login" >/dev/null
  curl -fsS --max-time 5 "$LEARNING_TELEGRAM_BOT_API_URL/state" >/dev/null
  if [ "${REPET_CI_SPLIT_NOTIFICATION_WORKER:-0}" = 1 ]; then
    kill -0 "$notification_worker"
    grep -q 'notification worker started' "$logs/notification-worker.log"
  fi
  "$work/telegram-bot" -check-learning > "$logs/telegram-check.log" 2>&1
  "$work/telegram-bot" > "$logs/telegram-bot.log" 2>&1 &
  workers="$workers $!"
fi

result=0
node --test --test-concurrency=1 --test-reporter=tap "$@" > "$logs/results.tap" 2>&1 || result=$?
cat "$logs/results.tap"
if [ "$result" -ne 0 ]; then exit "$result"; fi
if [ "$full_suite" = 1 ]; then
  node scripts/tests/browser-result.mjs "$suite" "$logs/results.tap"
fi
if [ "${REPET_CI_SPLIT_NOTIFICATION_WORKER:-0}" = 1 ]; then
  kill -0 "$notification_worker"
  if grep -Eq 'learning notifications queue cleanup failed|event expansion failed|queue claim failed|queue processing failed' "$logs/notification-worker.log"; then
    cat "$logs/notification-worker.log" >&2
    exit 1
  fi
fi
