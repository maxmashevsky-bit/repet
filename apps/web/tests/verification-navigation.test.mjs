import test from "node:test";
import assert from "node:assert/strict";
import {
  afterAuthentication, authHref, clearVerificationReturn, verificationHref, verificationReturn
} from "../shared/lib/auth-navigation.ts";

function browserStorage(t) {
  const entries = new Map();
  const previous = Object.getOwnPropertyDescriptor(globalThis, "window");
  const storage = {
    setItem: (key, value) => entries.set(key, value),
    getItem: key => entries.get(key) ?? null,
    removeItem: key => entries.delete(key)
  };
  Object.defineProperty(globalThis, "window", { configurable: true, value: { localStorage: storage } });
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, "window", previous);
    else delete globalThis.window;
  });
  return entries;
}

const params = new URLSearchParams();
const student = { id: "student", email_verified: false, email_verification_required: true };

test("login and registration keep the original invitation and workspace query", () => {
  for (const path of ["/invite/first", "/calendar?date=2027-02-12&view=week#lesson", "/messages?conversation=second"]) {
    for (const page of ["/login", "/register"]) {
      const href = new URL(authHref(page, path), "https://repet.invalid");
      assert.equal(href.pathname, page);
      assert.equal(href.searchParams.get("returnTo"), path);
    }
    assert.equal(afterAuthentication({ ...student, email_verified: true }, path), path);
  }
  assert.equal(authHref("/register", "//elsewhere.invalid/"), "/register");
});

test("the email link recovers its account's destination in a new tab and consumes it on continuation", t => {
  browserStorage(t);
  assert.equal(afterAuthentication(student, "/invite/first", true), "/verify-email?sent=1");
  assert.equal(verificationHref(student.id, "/calendar?view=week"), "/verify-email");
  assert.equal(verificationHref("second", "/tasks?a=3#last", false), "/verify-email?sent=0");
  assert.equal(verificationReturn(student.id, params), "/invite/first");
  assert.equal(verificationReturn("second", params), "/tasks?a=3#last");
  assert.equal(verificationReturn("unrelated", params), "/dashboard");
  clearVerificationReturn(student.id);
  assert.equal(verificationReturn(student.id, params), "/dashboard");
  assert.equal(verificationReturn("second", params), "/tasks?a=3#last");
});

test("verification destinations expire and reject auth links, external URLs and invalid records", t => {
  const entries = browserStorage(t);
  t.mock.timers.enable({ apis: ["Date"], now: 1_000 });
  for (const path of ["/verify-email#token=secret", "/reset-password?token=secret", "/api/v1/me", "//elsewhere.invalid/"]) {
    verificationHref(student.id, path);
    assert.equal(entries.size, 0);
  }
  verificationHref(student.id, "/invite/first");
  t.mock.timers.tick(60 * 60 * 1000);
  assert.equal(verificationReturn(student.id, params), "/dashboard");
  assert.equal(entries.size, 0);
  verificationHref(student.id, "/invite/first");
  const [key] = entries.keys();
  entries.set(key, "unreadable");
  assert.equal(verificationReturn(student.id, params), "/dashboard");
  assert.equal(entries.size, 0);
});

test("blocked storage retains a same-tab destination scoped to the authenticated account", t => {
  browserStorage(t);
  globalThis.window.localStorage.setItem = () => { throw new Error("unavailable"); };
  const url = new URL(verificationHref(student.id, "/invite/first"), "https://repet.invalid");
  assert.equal(verificationReturn(student.id, url.searchParams), "/invite/first");
  assert.equal(verificationReturn("other", url.searchParams), "/dashboard");
  url.searchParams.set("returnTo", "/verify-email#token=secret");
  assert.equal(verificationReturn(student.id, url.searchParams), "/dashboard");
});
