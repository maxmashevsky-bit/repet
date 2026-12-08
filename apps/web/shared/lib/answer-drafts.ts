import type { ExerciseAnswer } from "../api/exercises.ts";

export type AnswerDraftContext = { userID: string; runID: string; versionID: string };
export type AnswerDraftScope = AnswerDraftContext & { exerciseID: string; baseAttemptID: string | null };
export type AnswerDraftInput = { answer: ExerciseAnswer; requestID: string | null };
export type AnswerDraft = AnswerDraftInput & { updatedAt: number };
export type AnswerDraftStorage = Pick<Storage, "length" | "key" | "getItem" | "setItem" | "removeItem">;
export type AnswerDraftOptions = { storage?: AnswerDraftStorage | null; now?: number };

export const ANSWER_DRAFT_TTL_MS = 7 * 24 * 60 * 60 * 1000;
export const ANSWER_DRAFT_MAX_BYTES = 128 * 1024;
export const ANSWER_DRAFT_USER_MAX_BYTES = 1024 * 1024;
export const ANSWER_DRAFT_USER_MAX_COUNT = 128;
export const ANSWER_DRAFT_ACCOUNT_KEY = "repet:answer-draft-account:v1";
const prefix = "repet:answer-draft:v1:";
const scopeFields = ["userID", "runID", "versionID", "exerciseID", "baseAttemptID"];
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export class AnswerDraftError extends Error {
  readonly code: "invalid" | "size_limit" | "storage_unavailable" | "account_changed";
  constructor(code: AnswerDraftError["code"]) {
    const messages = {
      invalid: "Invalid answer draft.",
      size_limit: "Answer draft storage limit exceeded.",
      storage_unavailable: "Answer draft storage is unavailable.",
      account_changed: "The account for this answer draft has changed."
    };
    super(messages[code]);
    this.name = "AnswerDraftError";
    this.code = code;
  }
}

const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === "object" && !Array.isArray(value) && [Object.prototype, null].includes(Object.getPrototypeOf(value));
const exact = (value: Record<string, unknown>, fields: string[]) => Reflect.ownKeys(value).length === fields.length && fields.every(field => Object.hasOwn(value, field));
const text = (value: unknown, max: number): value is string => typeof value === "string" && value.length <= max && !value.includes("\0") && new TextDecoder().decode(new TextEncoder().encode(value)) === value;
const id = (value: unknown): value is string => text(value, 128) && value.trim().length > 0 && !/[\x00-\x1f\x7f]/.test(value);
const bytes = (value: string) => new TextEncoder().encode(value).length;

function validScope(value: unknown): value is AnswerDraftScope {
  return object(value) && exact(value, scopeFields) && [value.userID, value.runID, value.versionID, value.exerciseID].every(id) && (value.baseAttemptID === null || id(value.baseAttemptID));
}

// Drafts validate structure, not completeness or correctness of the student's answer.
function validInput(value: unknown): value is AnswerDraftInput {
  if (!object(value) || !exact(value, ["answer", "requestID"]) || value.requestID !== null && (typeof value.requestID !== "string" || !uuid.test(value.requestID)) || !object(value.answer)) return false;
  const answer = value.answer;
  return exact(answer, ["value"]) && text(answer.value, 20000) || exact(answer, ["selected"]) && Array.isArray(answer.selected) && answer.selected.length <= 66 && answer.selected.every(item => text(item, 1000));
}

function userPrefix(userID: string): string {
  if (!id(userID)) throw new AnswerDraftError("invalid");
  return `${prefix}${encodeURIComponent(userID)}:`;
}

export function answerDraftKey(scope: AnswerDraftScope): string {
  if (!validScope(scope)) throw new AnswerDraftError("invalid");
  return userPrefix(scope.userID) + JSON.stringify([scope.runID, scope.versionID, scope.exerciseID, scope.baseAttemptID]);
}

function access<T>(options: AnswerDraftOptions, run: (storage: AnswerDraftStorage, now: number) => T): T {
  const now = options.now ?? Date.now();
  if (!Number.isSafeInteger(now) || now < 0) throw new AnswerDraftError("invalid");
  try {
    const storage = options.storage === undefined ? (typeof window === "undefined" ? null : window.localStorage) : options.storage;
    if (!storage) throw new AnswerDraftError("storage_unavailable");
    return run(storage, now);
  } catch (error) {
    if (error instanceof AnswerDraftError) throw error;
    throw new AnswerDraftError("storage_unavailable");
  }
}

function decode(raw: string, key: string, now: number): (AnswerDraft & { scope: AnswerDraftScope }) | null {
  if (bytes(raw) > ANSWER_DRAFT_MAX_BYTES) return null;
  try {
    const value: unknown = JSON.parse(raw);
    if (!object(value) || !exact(value, ["schema", "scope", "answer", "requestID", "updatedAt"]) || value.schema !== 1 || !validScope(value.scope) || answerDraftKey(value.scope) !== key || !validInput({ answer: value.answer, requestID: value.requestID }) || !Number.isSafeInteger(value.updatedAt) || (value.updatedAt as number) < 0 || (value.updatedAt as number) > now || now - (value.updatedAt as number) >= ANSWER_DRAFT_TTL_MS) return null;
    return value as unknown as AnswerDraft & { scope: AnswerDraftScope };
  } catch { return null; }
}

function draftKeys(storage: AnswerDraftStorage, start: string): string[] {
  const keys: string[] = [];
  for (let index = 0; index < storage.length; index++) {
    const key = storage.key(index);
    if (key?.startsWith(start)) keys.push(key);
  }
  return keys;
}

export function answerDraftAccount(options: AnswerDraftOptions = {}): string | null {
  try { return access(options, storage => storage.getItem(ANSWER_DRAFT_ACCOUNT_KEY)); }
  catch { return null; }
}

export function setAnswerDraftAccount(userID: string | null, options: AnswerDraftOptions = {}): void {
  try {
    const keep = userID === null ? null : userPrefix(userID);
    access(options, storage => {
      if (userID === null) storage.removeItem(ANSWER_DRAFT_ACCOUNT_KEY);
      else if (storage.getItem(ANSWER_DRAFT_ACCOUNT_KEY) !== userID) storage.setItem(ANSWER_DRAFT_ACCOUNT_KEY, userID);
      for (const key of draftKeys(storage, prefix)) {
        if (keep === null || !key.startsWith(keep)) storage.removeItem(key);
      }
    });
  } catch {
    // A browser that blocks local storage can still sign in and out.
  }
}

export function readAnswerDraft(scope: AnswerDraftScope, options: AnswerDraftOptions = {}): AnswerDraft | null {
  const key = answerDraftKey(scope);
  return access(options, (storage, now) => {
    if (storage.getItem(ANSWER_DRAFT_ACCOUNT_KEY) !== scope.userID) return null;
    const raw = storage.getItem(key);
    if (raw === null) return null;
    const draft = decode(raw, key, now);
    if (!draft) { storage.removeItem(key); return null; }
    return { answer: draft.answer, requestID: draft.requestID, updatedAt: draft.updatedAt };
  });
}

export function writeAnswerDraft(scope: AnswerDraftScope, input: AnswerDraftInput, options: AnswerDraftOptions = {}): AnswerDraft {
  const key = answerDraftKey(scope);
  if (!validInput(input)) throw new AnswerDraftError("invalid");
  return access(options, (storage, now) => {
    if (storage.getItem(ANSWER_DRAFT_ACCOUNT_KEY) !== scope.userID) throw new AnswerDraftError("account_changed");
    const answer: ExerciseAnswer = "value" in input.answer ? { value: input.answer.value! } : { selected: [...input.answer.selected!] };
    const draft = { answer, requestID: input.requestID, updatedAt: now };
    const raw = JSON.stringify({ schema: 1, scope, ...draft });
    if (bytes(raw) > ANSWER_DRAFT_MAX_BYTES) throw new AnswerDraftError("size_limit");
    let total = bytes(key) + bytes(raw), count = 1;
    for (const otherKey of draftKeys(storage, userPrefix(scope.userID))) {
      const other = storage.getItem(otherKey);
      if (other === null) continue;
      if (!decode(other, otherKey, now)) { storage.removeItem(otherKey); continue; }
      if (otherKey !== key) { total += bytes(otherKey) + bytes(other); count++; }
    }
    if (total > ANSWER_DRAFT_USER_MAX_BYTES || count > ANSWER_DRAFT_USER_MAX_COUNT) throw new AnswerDraftError("size_limit");
    if (storage.getItem(ANSWER_DRAFT_ACCOUNT_KEY) !== scope.userID) throw new AnswerDraftError("account_changed");
    storage.setItem(key, raw);
    return draft;
  });
}

export function removeAnswerDraft(scope: AnswerDraftScope, options: AnswerDraftOptions = {}): void {
  const key = answerDraftKey(scope);
  access(options, storage => {
    if (storage.getItem(ANSWER_DRAFT_ACCOUNT_KEY) === scope.userID) storage.removeItem(key);
  });
}
