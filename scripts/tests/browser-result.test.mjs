import assert from "node:assert/strict";
import test from "node:test";
import { checkResult } from "./browser-result.mjs";

const ok = [
  "TAP version 13", "ok 1 - mobile application preserves inputs, test",
  "ok 2 - release journey: test", "1..2",
  "# tests 2", "# pass 2", "# fail 0", "# cancelled 0", "# skipped 0", "# todo 0", ""
].join("\n");
test("accepts a complete CI report", () => {
  checkResult("web", ok);
  checkResult("telegram", ok.replaceAll("\n", "\r\n"));
});
for (const key of ["skipped","todo","cancelled","fail"]) {
  test("rejects " + key, () => {
    assert.throws(() => checkResult("web", ok.replace("# " + key + " 0", "# " + key + " 1")));
  });
}
test("rejects empty, partial, duplicated or inconsistent totals", () => {
  for (const tap of ["", ok.slice(0, -10), ok + ok, ok.replace("# pass 2", "# pass 1"),
    ok.replace("# tests 2", "# tests 0").replace("# pass 2", "# pass 0")]) {
    assert.throws(() => checkResult("web", tap));
  }
});
test("rejects missing required web flows", () => {
  for (const name of ["release journey:", "mobile application preserves inputs,"]) {
    assert.throws(() => checkResult("web", ok.replace(name, "unrelated")));
  }
});
test("requires exactly two Telegram tests", () => {
  assert.throws(() => checkResult("telegram", ok.replace("# tests 2", "# tests 1").replace("# pass 2", "# pass 1")));
});
