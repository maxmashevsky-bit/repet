#!/bin/sh
# Read-only operator check. Do not send credentials or follow redirects.
set -eu
umask 077
hostname() {
  case "$1" in *[!a-z0-9.-]*) return 1;; esac
  [ "${#1}" -le 253 ] &&
    printf '%s\n' "$1" | LC_ALL=C grep -Exq '[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+'
}
if [ "$#" -ne 2 ] || ! hostname "$1" || ! hostname "$2" || [ "$1" = "$2" ]; then
  echo 'Usage: sh scripts/server-ingress-check.sh app.example.com lessons.example.net (distinct lowercase DNS names)' >&2
  exit 1
fi
work="$(mktemp -d)"
trap 'rm -rf "$work"' 0
trap 'exit 130' 1 2 15
probe() {
  status="$(curl --disable --silent --show-error --proto '=https' --connect-timeout 5 --max-time 15 \
    --dump-header "$work/headers" --output "$work/body" --write-out '%{http_code}' "https://$1$2")"
  if [ "$status" != "$3" ]; then
    printf 'Unexpected HTTP status on %s%s: %s (expected %s)\n' "$1" "$2" "$status" "$3" >&2
    exit 1
  fi
}
fail() { printf '%s\n' "$1" >&2; exit 1; }
probe "$1" /login 200
grep -Eiq '^strict-transport-security:[[:space:]]*max-age=[1-9][0-9]*' "$work/headers" ||
  fail 'App login is missing HSTS'
probe "$1" /api/v1/me 401
grep -Eq '"code"[[:space:]]*:[[:space:]]*"unauthorized"' "$work/body" ||
  fail 'App API did not return its unauthorized response'
probe "$2" / 404
grep -Eiq '^content-security-policy:.*sandbox[[:space:]]+allow-scripts[[:space:]]*;' "$work/headers" ||
  fail 'Preview response is missing the expected sandbox'
grep -Eiq "^content-security-policy:.*connect-src[[:space:]]+'none'[[:space:]]*;" "$work/headers" ||
  fail 'Preview response is missing its network restriction'
grep -Eiq '^referrer-policy:[[:space:]]*no-referrer[[:space:]]*$' "$work/headers" ||
  fail 'Preview response is missing its referrer restriction'
if grep -Eiq '^(set-cookie:|content-security-policy:.*allow-same-origin)' "$work/headers"; then
  fail 'Preview response must not set cookies or allow same-origin access'
fi
printf 'HTTPS routing, HSTS, API session guard, and preview isolation headers passed for %s and %s.\n' "$1" "$2"
