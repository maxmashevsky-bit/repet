import { randomBytes, randomUUID } from "node:crypto";
import { setTimeout as pause } from "node:timers/promises";
import { execFileSync } from "node:child_process";

const base = new URL(process.env.REPET_LOAD_URL ?? "http://127.0.0.1:8186");
const database = process.env.REPET_LOAD_DATABASE ?? "";
if (base.protocol !== "http:" || base.hostname !== "127.0.0.1" || base.origin !== base.href.replace(/\/$/, "") || !/^repet_p0_[a-z0-9_]+$/.test(database)) {
  throw new Error("Use a loopback API and declare its isolated repet_p0_* database.");
}

const groups = [10, 25, 50, 100];
const stageSeconds = Number(process.env.REPET_LOAD_SECONDS ?? 5);
if (!Number.isInteger(stageSeconds) || stageSeconds < 2 || stageSeconds > 12) throw new Error("Set a stage duration from 2 to 12 seconds.");

async function request(path, init = {}) {
  const response = await fetch(new URL(path, base), {...init, redirect: "error", signal: AbortSignal.timeout(10000)});
  const body = await response.text();
  return {response, body};
}

function percentile(sorted, quantile) {
  if (!sorted.length) return null;
  return Math.round(sorted[Math.max(0, Math.ceil(sorted.length * quantile) - 1)] * 100) / 100;
}

function measuredProcess() {
  const pid = process.env.REPET_LOAD_API_PID;
  if (!pid || !/^[1-9]\d*$/.test(pid)) return null;
  const [cpu, rss] = execFileSync("ps", ["-p", pid, "-o", "%cpu=,rss="], {encoding: "utf8"}).trim().split(/\s+/).map(Number);
  return {cpu_percent_snapshot: cpu, rss_kib_snapshot: rss};
}

const password = randomBytes(24).toString("hex");
const actors = [];
for (let i = 0; i < Math.max(...groups); i++) {
  const email = `${randomUUID()}@load.example.test`;
  const started = performance.now();
  const {response, body} = await request("/api/v1/auth/register", {method: "POST", headers: {"Content-Type": "application/json"},
    body: JSON.stringify({email, display_name: "Synthetic load account", password, accept_terms: true})});
  const cookie = response.headers.getSetCookie().find(value => value.startsWith("repet_session="))?.split(";", 1)[0];
  if (response.status !== 201 || !cookie) throw new Error(`Fixture registration stopped at ${i}, HTTP ${response.status}. Use the isolated runner with the documented test quotas.`);
  actors.push({email, id: JSON.parse(body).user.id, cookie, registrationMs: performance.now() - started});
}

const snapshots = [];
const day = new Date();
const until = new Date(day.getTime() + 7 * 24 * 3600 * 1000);
const calendar = `/api/v1/calendar/lessons?${new URLSearchParams({from: day.toISOString(), to: until.toISOString()})}`;
for (const count of groups) {
  const times = [];
  const statuses = {};
  const loginStarted = performance.now();
  const login = await request("/api/v1/auth/login", {method: "POST", headers: {"Content-Type": "application/json"},
    body: JSON.stringify({email: actors[0].email, password})});
  const loginMs = performance.now() - loginStarted;
  if (login.response.status !== 200) throw new Error(`Login probe returned ${login.response.status}`);

  const started = performance.now();
  const deadline = started + stageSeconds * 1000;
  await Promise.all(actors.slice(0, count).map(async (actor, index) => {
    const paths = ["/api/v1/dashboard", calendar, "/api/v1/assignments", "/api/v1/messages/conversations", `/api/v1/learning-analytics/${actor.id}`];
    for (let turn = index; performance.now() < deadline; turn++) {
      const requestStarted = performance.now();
      let status;
      try {
        const {response} = await request(paths[turn % paths.length], {headers: {Cookie: actor.cookie}});
        status = String(response.status);
      } catch {
        status = "transport_error";
      }
      times.push(performance.now() - requestStarted);
      statuses[status] = (statuses[status] ?? 0) + 1;
      await pause(200);
    }
  }));
  const elapsed = (performance.now() - started) / 1000;
  const metrics = (await request("/metrics")).body;
  const pool = Object.fromEntries(metrics.split("\n").flatMap(line => {
    const match = /^(repet_postgres_(?:connections|acquired_connections|xact_rollbacks_total|up)|repet_go_heap_bytes) (\d+)$/.exec(line);
    return match ? [[match[1], Number(match[2])]] : [];
  }));
  times.sort((a, b) => a - b);
  snapshots.push({vu: count, requests: times.length, seconds: elapsed, rps: times.length / elapsed,
    p50_ms: percentile(times, 0.50), p95_ms: percentile(times, 0.95), p99_ms: percentile(times, 0.99),
    error_rate: (times.length - (statuses["200"] ?? 0)) / times.length, statuses, login_ms: loginMs, process: measuredProcess(), pool});
}
const registrations = actors.map(actor => actor.registrationMs).sort((a, b) => a - b);
console.log(JSON.stringify({kind: "synthetic-read-mix", registration_p95_ms: percentile(registrations, 0.95), stages: snapshots}, null, 2));
if (snapshots.some(stage => stage.error_rate > 0)) process.exitCode = 1;
