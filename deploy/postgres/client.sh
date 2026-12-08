#!/bin/sh
set -eu

if [ -n "${REPET_DB_CLIENT_PASSWORD_FILE:-}" ]; then
  PGPASSWORD=$(cat "$REPET_DB_CLIENT_PASSWORD_FILE")
else
  PGPASSWORD=${REPET_DB_CLIENT_PASSWORD:-}
fi
: "${PGPASSWORD:?Configure the database maintenance credential}"
export PGPASSWORD
exec "$@"
