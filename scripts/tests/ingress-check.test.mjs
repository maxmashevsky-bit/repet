import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { resolve, join } from "node:path";
import { fileURLToPath } from "node:url";
import { spawnSync } from "node:child_process";

const root = fileURLToPath(new URL("../..", import.meta.url));
const script = resolve(root, "scripts/server-ingress-check.sh");
const hosts = ["repet.example.test", "preview.example.test"];
function fixture(t, mode, args = hosts) {
  mkdirSync(join(root, "tmp"), { recursive: true });
  const dir = mkdtempSync(join(root, "tmp/ingress-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const log = join(dir, "requests");
  writeFileSync(log, "");
  writeFileSync(join(dir, "curl"), `#!/bin/sh
set -eu
[ "$1" = "--disable" ]
while [ "$#" -gt 1 ]; do
  case "$1" in
    --insecure|-k|--location|-L|--user|-u) exit 89;;
    --dump-header) headers="$2"; shift;;
    --output) body="$2"; shift;;
  esac
  shift
done
printf '%s\\n' "$1" >> "$TEST_CURL_LOG"
[ "$TEST_MODE" != tls-invalid ] || exit 60
printf '' > "$headers"
printf '' > "$body"
case "$1" in
  https://repet.example.test/login)
    printf 'Strict-Transport-Security: max-age=31536000\\r\\n' > "$headers"
    printf 200;;
  https://repet.example.test/api/v1/me)
    if [ "$TEST_MODE" = unknown-api ]; then printf 404; exit 0; fi
    printf '{"error":{"code":"unauthorized"}}' > "$body"
    printf 401;;
  https://preview.example.test/)
    printf 'Referrer-Policy: no-referrer\\r\\n' > "$headers"
    if [ "$TEST_MODE" != preview-unisolated ]; then
      printf "Content-Security-Policy: default-src 'none'; connect-src 'none'; sandbox allow-scripts; frame-ancestors https://repet.example.test\\r\\n" >> "$headers"
    fi
    if [ "$TEST_MODE" = preview-same-origin ]; then
      printf 'Content-Security-Policy: sandbox allow-scripts allow-same-origin\\r\\n' >> "$headers"
    fi
    if [ "$TEST_MODE" = preview-cookie ]; then
      printf 'Set-Cookie: synthetic=unexpected\\r\\n' >> "$headers"
    fi
    printf 404;;
  *) exit 90;;
esac
`, { mode: 0o700 });
  const result = spawnSync("/bin/sh", [script, ...args], {
    encoding: "utf8", env: { ...process.env, PATH: dir + ":/usr/bin:/bin", TEST_CURL_LOG: log, TEST_MODE: mode }
  });
  return { ...result, urls: readFileSync(log, "utf8").trim().split("\n").filter(Boolean) };
}

test("checks all three HTTPS routes without weakening curl protections", t => {
  const r = fixture(t, "good");
  assert.equal(r.status, 0, r.stderr);
  assert.deepEqual(r.urls, ["https://repet.example.test/login", "https://repet.example.test/api/v1/me", "https://preview.example.test/"]);
});
for (const mode of ["tls-invalid", "unknown-api", "preview-unisolated", "preview-same-origin", "preview-cookie"]) {
  test(`fails closed on ${mode}`, t => assert.notEqual(fixture(t, mode).status, 0));
}
test("rejects invalid and shared domains without sending requests", t => {
  for (const args of [[hosts[0], hosts[0]], ["http://" + hosts[0], hosts[1]], [hosts[0] + "\n" + hosts[1], hosts[1]]]) {
    const r = fixture(t, "good", args);
    assert.notEqual(r.status, 0);
    assert.deepEqual(r.urls, []);
  }
});
