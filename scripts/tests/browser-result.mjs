import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

// Accept only a complete node:test TAP summary for an entire CI suite.
// Targeted developer invocations still use node's original exit status.
export function checkResult(suite, tap) {
  if (!["web", "telegram"].includes(suite)) throw new Error("Unknown browser suite");
  const values = {};
  for (const key of ["tests", "pass", "fail", "skipped", "cancelled", "todo"]) {
    const found = [...tap.matchAll(new RegExp("^# " + key + " ([0-9]+)$", "gm"))];
    if (found.length !== 1) throw new Error("Expected one TAP total for " + key);
    values[key] = Number(found[0][1]);
    if (!Number.isSafeInteger(values[key])) throw new Error("Invalid TAP total");
  }
  if (values.tests < 1 || values.tests !== values.pass || values.fail ||
      values.skipped || values.cancelled || values.todo) {
    throw new Error("Browser suite incomplete: " + JSON.stringify(values));
  }
  if (suite === "telegram" && values.pass !== 2) throw new Error("Expected both Telegram scenarios");
  if (suite === "web") {
    for (const label of ["release journey:", "mobile application preserves inputs,"]) {
      if (!tap.split(/\r?\n/).some(line => /^ok [0-9]+ - /.test(line) &&
          line.replace(/^ok [0-9]+ - /, "").startsWith(label))) {
        throw new Error("Required browser test not passed: " + label);
      }
    }
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  checkResult(process.argv[2], readFileSync(process.argv[3], "utf8"));
}
