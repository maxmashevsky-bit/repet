import { test } from "node:test";
import assert from "node:assert/strict";
import {
  ANSWER_DRAFT_TTL_MS, answerDraftAccount, answerDraftKey, readAnswerDraft,
  removeAnswerDraft, setAnswerDraftAccount, writeAnswerDraft
} from "../shared/lib/answer-drafts.ts";

function localStorageFixture() {
  const items = new Map();
  return {
    get length() { return items.size; },
    key: index => [...items.keys()][index] ?? null,
    getItem: key => items.get(key) ?? null,
    setItem: (key, value) => items.set(key, value),
    removeItem: key => items.delete(key)
  };
}

const scope = { userID: "student-a", runID: "run-a", versionID: "version-a", exerciseID: "exercise-a", baseAttemptID: null };

test("a reload restores incomplete input only for its account, run, version, exercise and base attempt", () => {
  const storage = localStorageFixture();
  setAnswerDraftAccount(scope.userID, { storage });
  const answer = { selected: [] };
  writeAnswerDraft(scope, { answer, requestID: null }, { storage, now: 100 });
  assert.deepEqual(readAnswerDraft({ ...scope }, { storage, now: 101 }), { answer, requestID: null, updatedAt: 100 });
  for (const mismatch of [{ userID: "student-b" }, { runID: "run-b" }, { versionID: "version-b" }, { exerciseID: "exercise-b" }, { baseAttemptID: "attempt-a" }]) {
    assert.equal(readAnswerDraft({ ...scope, ...mismatch }, { storage, now: 101 }), null);
  }
  assert.ok(storage.getItem(answerDraftKey(scope)));
  assert.equal(readAnswerDraft(scope, { storage, now: 100 + ANSWER_DRAFT_TTL_MS }), null);
  assert.equal(storage.getItem(answerDraftKey(scope)), null);
  assert.equal(answerDraftAccount({ storage }), scope.userID);
});

test("the retry payload and nonce survive reload until confirmation; editing resets the nonce", () => {
  const storage = localStorageFixture();
  setAnswerDraftAccount(scope.userID, { storage });
  const requestID = crypto.randomUUID();
  const payload = { answer: { value: "2/4" }, requestID };
  writeAnswerDraft(scope, payload, { storage, now: 100 });
  assert.deepEqual(readAnswerDraft({ ...scope }, { storage, now: 101 }), { ...payload, updatedAt: 100 });
  writeAnswerDraft(scope, { answer: { value: "3/4" }, requestID: null }, { storage, now: 102 });
  assert.equal(readAnswerDraft(scope, { storage, now: 103 }).requestID, null);
  removeAnswerDraft(scope, { storage });
  assert.equal(readAnswerDraft(scope, { storage, now: 103 }), null);
});

test("switching accounts and signing out clears drafts without touching unrelated storage", () => {
  const storage = localStorageFixture();
  const input = { answer: { value: "draft" }, requestID: null };
  const peer = { ...scope, userID: "student-a:peer" };
  const other = { ...scope, runID: "other" };
  setAnswerDraftAccount(scope.userID, { storage });
  writeAnswerDraft(scope, input, { storage });
  writeAnswerDraft(other, input, { storage });
  storage.setItem("unrelated", "keep");

  setAnswerDraftAccount(peer.userID, { storage });
  assert.equal(answerDraftAccount({ storage }), peer.userID);
  assert.equal(storage.getItem(answerDraftKey(scope)), null);
  assert.equal(storage.getItem(answerDraftKey(other)), null);
  assert.throws(() => writeAnswerDraft(scope, input, { storage }), { code: "account_changed" });
  writeAnswerDraft(peer, input, { storage });
  setAnswerDraftAccount(peer.userID, { storage });
  assert.deepEqual(readAnswerDraft(peer, { storage }).answer, input.answer);

  setAnswerDraftAccount(null, { storage });
  assert.equal(answerDraftAccount({ storage }), null);
  assert.equal(storage.getItem(answerDraftKey(peer)), null);
  assert.equal(storage.getItem("unrelated"), "keep");
});
