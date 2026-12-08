import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { createHmac } from "node:crypto";
import { isAbsolute } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as delay } from "node:timers/promises";
import { promisify } from "node:util";

const run = promisify(execFile);
const coreDirectory = fileURLToPath(new URL("../../../services/core/", import.meta.url));

function localOrigin(value, setting, allowHTTPS = false) {
  assert.ok(value, `Set ${setting} to the isolated E2E server`);
  const url = new URL(value);
  assert.ok((url.protocol === "http:" || (allowHTTPS && url.protocol === "https:")) && url.hostname === "127.0.0.1" && url.origin === value,
    `${setting} must be a loopback origin`);
  return url.origin;
}

export async function issueTutorInvitation(baseURL, email) {
  const origin = localOrigin(baseURL, "REPET_E2E_URL", true);
  assert.ok(/^[a-z0-9-]+@example\.test$/.test(email), "Tutor fixture requires a synthetic email");
  const binary = process.env.REPET_E2E_API_BIN;
  assert.ok(binary && isAbsolute(binary), "Set REPET_E2E_API_BIN to the absolute path of the local API binary");
  const databaseURL = process.env.REPET_E2E_AUTH_DATABASE_URL;
  assert.ok(databaseURL, "Set REPET_E2E_AUTH_DATABASE_URL to the database of the isolated E2E server");
  const database = new URL(databaseURL);
  assert.ok(["postgresql:", "postgres:"].includes(database.protocol) && database.hostname === "127.0.0.1"
    && /^\/(?:repet_e2e_[a-z0-9_]+|repet_(?:review13|integration)_preview)$/.test(database.pathname)
    && [...database.searchParams.keys()].every(key => key === "sslmode") && !database.hash,
  "The tutor fixture requires a dedicated loopback E2E database");

  const { stdout } = await run(binary, ["-issue-tutor-invite", email], {
    cwd: coreDirectory, timeout: 20_000,
    env: {
      APP_ENV: "development", APP_PUBLIC_URL: origin, DATABASE_URL: database.href,
      CORS_ALLOWED_ORIGINS: origin, HTML_PREVIEW_PUBLIC_URL: "http://html.localhost:8081"
    }
  });
  const link = new URL(stdout.trim());
  assert.ok(link.origin === origin && link.pathname === "/tutor-invite" && !link.search && /^#token=[A-Za-z0-9_-]{43}$/.test(link.hash),
    "The operator command did not return a tutor invitation for the E2E server");
  return link;
}

export async function confirmationLink(baseURL, email) {
  const origin = localOrigin(baseURL, "REPET_E2E_URL", true);
  const mailbox = localOrigin(process.env.REPET_MAILPIT_URL, "REPET_MAILPIT_URL");
  let message;
  const deadline = Date.now() + 15_000;
  do {
    const messages = await fetch(mailbox + "/api/v1/messages", { signal: AbortSignal.timeout(5_000) });
    assert.equal(messages.status, 200);
    const list = await messages.json();
    message = list.messages?.find(item => item.To.some(to => to.Address === email) && item.Subject === "Репет: подтвердите почту");
    if (!message) await delay(200);
  } while (!message && Date.now() < deadline);
  assert.ok(message, "Test mailbox did not receive the verification email");

  const detail = await fetch(mailbox + `/api/v1/message/${encodeURIComponent(message.ID)}`, { signal: AbortSignal.timeout(5_000) });
  assert.equal(detail.status, 200);
  const { Text } = await detail.json();
  const link = Text.match(/https?:\/\/[^\s]+\/verify-email#token=[A-Za-z0-9_-]+/)?.[0];
  assert.ok(link, "Email missing its confirmation link");
  assert.equal(new URL(link).origin, origin);
  return link;
}

export async function registerFixture(api, baseURL, { role, ...data }) {
  localOrigin(baseURL, "REPET_E2E_URL", true);
  assert.ok(role === "tutor" || role === "student", "Unexpected account fixture role");
  const invitation = role === "tutor" ? await issueTutorInvitation(baseURL, data.email) : null;
  const registration = await api.post("/api/v1/auth/register", { data });
  assert.equal(registration.status(), 201, "Could not register the browser fixture");
  const registered = await registration.json();
  assert.equal(registered.user.role, "student");
  let user = registered.user;

  if (!user.email_verified && (invitation || user.email_verification_required)) {
    if (!registered.verification_email_sent) {
      const resend = await api.post("/api/v1/auth/verification-email", { data: {} });
      assert.equal(resend.status(), 200, "Could not send the fixture verification email");
    }
    const link = new URL(await confirmationLink(baseURL, data.email));
    const token = new URLSearchParams(link.hash.slice(1)).get("token");
    const verify = await api.post("/api/v1/auth/verify-email", { data: { token } });
    assert.equal(verify.status(), 200, "Could not confirm the browser fixture email");
    user = (await verify.json()).user;
  }
  if (invitation) {
    const token = new URLSearchParams(invitation.hash.slice(1)).get("token");
    const accepted = await api.post("/api/v1/auth/tutor-invitations/accept", { data: { token } });
    assert.equal(accepted.status(), 200, "Could not activate the tutor fixture");
    user = (await accepted.json()).user;
  }
  assert.equal(user.role, role);
  return { ...registered, user };
}

export async function enrollFixtureMFA(api, password) {
  const enrollment = await api.post("/api/v1/auth/mfa/enroll", { data: { password } });
  assert.equal(enrollment.status(), 200, "Could not enroll MFA for the fixture");
  const { setup_key: key } = await enrollment.json();
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const bits = [...key].map(char => {
    assert.notEqual(alphabet.indexOf(char), -1);
    return alphabet.indexOf(char).toString(2).padStart(5, "0");
  }).join("");
  const secret = Buffer.from((bits.match(/.{8}/g) || []).map(byte => parseInt(byte, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)));
  const hash = createHmac("sha1", secret).update(counter).digest();
  const value = (hash.readUInt32BE(hash.at(-1) & 15) & 0x7fffffff) % 1_000_000;
  const confirmation = await api.post("/api/v1/auth/mfa/confirm", { data: { code: String(value).padStart(6, "0") } });
  assert.equal(confirmation.status(), 200, "Could not confirm MFA for the fixture");
  return (await confirmation.json()).recovery_codes;
}
