import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url), ts = require("typescript");
function compile(path, imports = {}) {
  const source = readFileSync(new URL(path, import.meta.url), "utf8");
  const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText;
  const exports = {};
  new Function("exports", "require", compiled)(exports, (name) => {
    assert.ok(name in imports, `unexpected import: ${name}`);
    return imports[name];
  });
  return exports;
}
const { ExerciseCreateOutbox } = compile("../features/lesson-library/catalog-write-guards.ts");

test("exercise retry retains nonce, payload and expected revision until acknowledged", () => {
  const outbox = new ExerciseCreateOutbox();
  const input = { kind: "text", prompt: "Original", options: [], difficulty: 1, position: 0, answer_key: { answer: "private" } };
  const first = outbox.begin("stable-client-id", input, 3, "original-signature");
  input.prompt = "Edited after response loss";
  input.answer_key.answer = "edited key";
  const retry = outbox.begin("stable-client-id", input, 99, "new-signature");
  assert.equal(retry, first);
  assert.equal(retry.nonce, "stable-client-id");
  assert.equal(retry.expectedRevision, 3);
  assert.equal(retry.input.prompt, "Original");
  assert.equal(retry.input.answer_key.answer, "private");
  assert.equal(retry.signature, "original-signature");
  outbox.complete("stable-client-id");
  assert.equal(outbox.get("stable-client-id"), undefined);
});

test("catalog writes carry explicit revisions and POST uses the supplied stable nonce", async () => {
  const calls = [];
  const api = compile("../shared/api/catalog.ts", { "./client": { request: async (path, init) => { calls.push({ path, ...init }); return { id: "exercise", draft_revision: 8 }; } } }).catalogApi;
  const input = { kind: "text", prompt: "Question", difficulty: 1, position: 0, options: [], answer_key: { answer: "key" } };
  await api.saveExercise("lesson", input, 7, undefined, "stable-nonce");
  await api.saveExercise("lesson", input, 7, undefined, "stable-nonce");
  assert.deepEqual(calls[0], calls[1]);
  assert.equal(calls[0].headers["Idempotency-Key"], "stable-nonce");
  assert.equal(JSON.parse(calls[0].body).expected_revision, 7);
  assert.throws(() => api.saveExercise("lesson", input, 7), /stable request nonce/);
  await api.saveExercise("lesson", input, 8, "exercise");
  await api.updateLesson("lesson", { title: "Changed" }, 9);
  await api.publishLesson("lesson", 10);
  assert.deepEqual(calls.slice(2).map((call) => JSON.parse(call.body).expected_revision), [8, 9, 10]);
  assert.equal(calls[2].method, "PUT");
});

test("catalog conflict is propagated without fetching or rebasing revisions", async () => {
  const conflict = new Error("conflict");
  const calls = [];
  const api = compile("../shared/api/catalog.ts", { "./client": { request: async (...args) => { calls.push(args); throw conflict; } } }).catalogApi;
  await assert.rejects(api.updateLesson("lesson", { title: "Local edit" }, 3), (error) => error === conflict);
  assert.equal(calls.length, 1);
  assert.equal(JSON.parse(calls[0][1].body).expected_revision, 3);
});
