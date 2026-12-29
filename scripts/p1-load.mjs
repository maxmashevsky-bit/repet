import { createHash, randomBytes, randomUUID } from "node:crypto";
import { execFileSync } from "node:child_process";
import { availableParallelism, platform, arch, totalmem } from "node:os";
import { writeFile } from "node:fs/promises";
import { setTimeout as sleep } from "node:timers/promises";
import { completeStudy, prepareStudy, syntheticPDF } from "./p1-load-study.mjs";

const env = process.env;
const base = new URL(env.REPET_P1_BASE);
const dsn = env.REPET_P1_TEST_DSN;
if (base.origin !== base.href.slice(0, -1) || base.protocol !== "http:" || base.hostname !== "127.0.0.1" ||
    !/^host='[^']+\/tmp\/l\.[a-zA-Z0-9]+' port=\d+ user=repet_load dbname=repet_p1_load sslmode=disable$/.test(dsn)) {
  throw new Error("Start the isolated API and PostgreSQL with scripts/p1-load.sh");
}
const mode = env.REPET_P1_MODE ?? "smoke";
const includeStudy = env.REPET_P1_STUDY === "1";
const includeHistory = env.REPET_P1_HISTORY === "1";
if (includeHistory && !includeStudy) throw new Error("REPET_P1_HISTORY requires REPET_P1_STUDY=1");
const includePDF = Boolean(env.REPET_P1_PDF_WORKER_PORT);
const levels = [10, 25, 50, 100, 250, 500, 1000];
const maximum = Number(env.REPET_P1_MAX_VU ?? 10);
if (!levels.includes(maximum)) throw new Error("REPET_P1_MAX_VU must be 10, 25, 50, 100, 250, 500 or 1000");
const seconds = Number(env.REPET_P1_SECONDS ?? (mode === "soak" ? 900 : 15));
if (!Number.isInteger(seconds) || seconds < 3 || seconds > 3600) throw new Error("Use a stage duration of 3–3600 seconds");
const ramp = levels.filter(level => level <= maximum).map(vu => ({vu, seconds}));
const scenarios = {
  smoke: [{vu: 1, seconds}],
  load: ramp,
  stress: ramp,
  spike: [{vu: 10, seconds}, {vu: maximum, seconds}, {vu: 10, seconds}],
  soak: [{vu: maximum, seconds}],
  recovery: [...ramp, {vu: 10, seconds}],
  concurrent: [{vu: 2, seconds}],
};
if (!Object.hasOwn(scenarios, mode)) throw new Error("Unknown load scenario");

function sql(input) {
  return execFileSync(env.REPET_P1_PSQL, [dsn, "-XqAt", "-v", "ON_ERROR_STOP=1"],
    {encoding: "utf8", input, env: { PATH: env.PATH }, maxBuffer: 4 << 20}).trim();
}
if (sql("select current_database() || ':' || current_user || ':' || current_setting('listen_addresses')") !== "repet_p1_load:repet_load:") {
  throw new Error("Unexpected test database identity");
}

async function request(path, actor, options = {}, origin = base) {
  const start = performance.now();
  const headers = new Headers(options.headers);
  if (actor) headers.set("Cookie", `repet_session=${actor.token}`);
  if (options.body) headers.set("Content-Type", "application/json");
  const response = await fetch(new URL(path, origin), { ...options, headers, redirect: "error", signal: AbortSignal.timeout(8000) });
  const body = await response.text();
  return { response, body, ms: performance.now() - start };
}

const email = "login-fixture@load.example.test";
const password = randomBytes(18).toString("hex");
const registered = await request("/api/v1/auth/register", null, {method: "POST",
  body: JSON.stringify({email, password, display_name: "Synthetic login", accept_terms: true})});
if (registered.response.status !== 201) throw new Error(`Synthetic registration returned ${registered.response.status}`);
const actors = Array.from({length: maximum}, (_, i) => {
  const token = randomBytes(32).toString("base64url");
  const tutorToken = randomBytes(32).toString("base64url");
  return {id: randomUUID(), tutorId: randomUUID(), conversation: randomUUID(), token, tutorToken, number: i};
});
const organization = "'00000000-0000-4000-8000-000000000001'";
const digest = token => createHash("sha256").update(token).digest("hex");
const values = actors.map(a => `('${a.id}','${a.tutorId}','${a.conversation}','${digest(a.token)}','${digest(a.tutorToken)}',${a.number})`).join(",\n");
sql(`
begin;
create temporary table fixture(id uuid, tutor uuid, conversation uuid, student_hash text, tutor_hash text, n int);
insert into fixture values ${values};
insert into users(id,organization_id,email,display_name,role,email_verified_at)
select id,${organization},'student-'||n||'@load.example.test','Synthetic student','student',now() from fixture
union all select tutor,${organization}::uuid,'tutor-'||n||'@load.example.test','Synthetic tutor','tutor',now() from fixture;
insert into student_profiles(user_id) select id from fixture;
insert into tutor_profiles(user_id) select tutor from fixture;
insert into relations(id,organization_id,tutor_id,student_id,status)
select gen_random_uuid(),${organization},tutor,id,'active' from fixture;
${includeStudy ? `
insert into relations(id,organization_id,tutor_id,student_id,status)
select gen_random_uuid(),${organization},(select tutor from fixture where n=0),id,'active' from fixture where n>0;
` : ""}
insert into conversations(id,organization_id,relation_id,tutor_id,student_id)
select conversation,r.organization_id,r.id,tutor,fixture.id
from fixture join relations r on r.student_id=fixture.id and r.tutor_id=fixture.tutor;
insert into sessions(id,organization_id,user_id,token_hash,expires_at)
select gen_random_uuid(),${organization},id,student_hash,now()+interval '4h' from fixture
union all select gen_random_uuid(),${organization}::uuid,tutor,tutor_hash,now()+interval '4h' from fixture;
insert into messages (id,organization_id,conversation_id,author_id,body,idempotency_key,created_at)
select gen_random_uuid(),${organization},conversation,tutor,'Synthetic message',gen_random_uuid()::text,now()-series.n*interval '1 minute'
from fixture cross join generate_series(1,12) as series(n);
commit;
analyze;
select pg_stat_statements_reset();
`);

const startDate = new Date();
const calendar = `/api/v1/calendar/lessons?${new URLSearchParams({
  from: startDate.toISOString(), to: new Date(+startDate + 7 * 86400000).toISOString(),
})}`;
function operations(a) {
  const tutor = {token: a.tutorToken};
  const conversation = `/api/v1/messages/conversations/${a.conversation}`;
  return [
    ["dashboard", "/api/v1/dashboard", a], ["calendar", calendar, a],
    ["catalog", "/api/v1/catalog/courses", tutor], ["bank", "/api/v1/exercise-bank", tutor],
    ["assignments", "/api/v1/assignments", a], ["attempt_history", "/api/v1/study-sessions", a],
    ["exams", "/api/v1/exam-specifications", a], ["messages", conversation, a],
    ["analytics", `/api/v1/learning-analytics/${a.id}`, a],
    ["notifications", "/api/v1/notifications", a],
    ["message_write", conversation, a, {method: "POST", body: '{"body":"Synthetic load message"}'}],
  ];
}
const quantile = (values, p) => values.length ? Math.round(values[Math.ceil(values.length * p) - 1] * 100) / 100 : null;
function summarize(samples) {
  const times = samples.map(sample => sample.ms).sort((a, b) => a - b);
  return {requests: times.length, p50_ms: quantile(times, .50), p95_ms: quantile(times, .95),
    p99_ms: quantile(times, .99), errors: samples.filter(s => s.failed).length};
}
async function snapshot() {
  const metrics = (await request("/metrics")).body;
  const pattern = /^(repet_(?:postgres_(?:up|connections|acquired_connections|pool_max_connections|xact_rollbacks_total)|go_(?:heap_bytes|goroutines)|pdf_queue_oldest_ready_seconds|pdf_imports\{status="queued"\})) ([\d.e+-]+)$/gm;
  let processSample = null;
  try {
    const [cpu, rss] = execFileSync("ps", ["-p", env.REPET_P1_API_PID, "-o", "%cpu=,rss="], {encoding: "utf8"}).trim().split(/\s+/).map(Number);
    processSample = {cpu_percent: cpu, rss_kib: rss};
  } catch { /* Process stats are optional on restricted hosts. */ }
  return {process: processSample, metrics: Object.fromEntries(Array.from(metrics.matchAll(pattern), m => [m[1], Number(m[2])]))};
}
const login = await request("/api/v1/auth/login", null, {method: "POST", body: JSON.stringify({email, password})});
if (login.response.status !== 200) throw new Error(`Login probe returned ${login.response.status}`);
async function send(name, path, actor, payload, expected, track = () => {}) {
  const before = performance.now();
  let status = "transport_error";
  try {
    const {response, body} = await request(path, actor, {method: "POST", body: JSON.stringify(payload)});
    status = String(response.status);
    if (response.status !== expected) throw new Error(`${name} returned HTTP ${status}, expected ${expected}`);
    try { return JSON.parse(body); }
    catch {
      status = "invalid_response";
      throw new Error(`${name} returned an invalid JSON response`);
    }
  } finally {
    track(name, performance.now() - before, status, expected);
  }
}
const study = includeStudy ? await prepareStudy(send, {token: actors[0].tutorToken}) : null;
const pdf = includePDF ? syntheticPDF() : null;
const report = {mode, environment: {platform: platform(), arch: arch(), cpus: availableParallelism(), memory_bytes: totalmem()},
  registration_ms: registered.ms, login_ms: login.ms, stages: []};
let gateFailed = false;
if (mode === "concurrent") {
  const [a] = actors;
  const conversation = `/api/v1/messages/conversations/${a.conversation}`;
  const key = randomUUID();
  const secondPort = env.REPET_P1_SECOND_API_PORT;
  if (secondPort && !/^\d{4,5}$/.test(secondPort)) throw new Error("Invalid second loopback port");
  const second = secondPort ? new URL(`http://127.0.0.1:${secondPort}`) : base;
  const responses = await Promise.all(Array.from({length: 8}, (_, i) => request(conversation, a,
    {method: "POST", headers: {"Idempotency-Key": key}, body: '{"body":"Synthetic concurrent message"}'}, i % 2 ? second : base)));
  const rows = Number(sql(`select count(*) from messages where idempotency_key='${key}'`));
  const ids = new Set(responses.map(({body}) => JSON.parse(body).id));
  report.concurrent = {api_instances: secondPort ? 2 : 1, responses: responses.map(({response}) => response.status),
    distinct_response_ids: ids.size, persisted_rows: rows};
  gateFailed = rows !== 1 || ids.size !== 1 || ids.has(undefined) || responses.some(({response}) => response.status !== 201);
}
for (const stage of scenarios[mode]) {
  const started = performance.now();
  const samples = [];
  const operationsSeen = new Set();
  const statuses = {};
  const resources = [];
  const track = (name, ms, status, expected) => {
    samples.push({name, ms, failed: status !== String(expected)});
    operationsSeen.add(name);
    statuses[status] = (statuses[status] ?? 0) + 1;
  };
  const timer = setInterval(() => { snapshot().then(s => resources.push(s), () => {}); }, 5000);
  try {
    await Promise.all(actors.slice(0, stage.vu).map(async (actor, index) => {
      const schedule = operations(actor);
      const measuredSend = (name, path, identity, payload, expected) => send(name, path, identity, payload, expected, track);
      try {
        if (study) await completeStudy(measuredSend, actor, study);
        if (pdf && index < 5) {
          await measuredSend("pdf_import", "/api/v1/pdf-imports", {token: actor.tutorToken},
            {request_id: randomUUID(), filename: "synthetic.pdf", data_base64: pdf, rights_status: "own",
              license: "Synthetic fixture", source_label: "Synthetic fixture"}, 202);
        }
      } catch (error) {
        console.error(error.message);
      }
      for (let turn = index; performance.now() - started < stage.seconds * 1000; turn++) {
        const [name, path, identity, options] = schedule[turn % schedule.length];
        const before = performance.now();
        let status;
        try { status = String((await request(path, identity, options)).response.status); }
        catch { status = "transport_error"; }
        track(name, performance.now() - before, status, options ? 201 : 200);
        await sleep(mode === "stress" ? 175 : 350);
      }
    }));
  } finally {
    clearInterval(timer);
  }
  const duration = (performance.now() - started) / 1000;
  const summary = summarize(samples);
  report.stages.push({...stage, ...summary, rps: samples.length / duration, error_rate: summary.errors / Math.max(summary.requests, 1), statuses,
    operations: Object.fromEntries([...operationsSeen].map(name => [name, summarize(samples.filter(sample => sample.name === name))])),
    resources: [...resources, await snapshot()]});
  if (summary.requests === 0 || summary.errors / summary.requests > .01 || summary.p95_ms > 1000) {
    gateFailed = true;
    break;
  }
}
await sleep(2000);
report.after_cooldown = await snapshot();
if (pdf) {
  const drainStarted = performance.now();
  let states;
  do {
    states = JSON.parse(sql("select coalesce(json_object_agg(status, jobs),'{}') from (select status,count(*) as jobs from pdf_imports group by status) grouped"));
    if (!states.queued && !states.extracting) break;
    await sleep(1000);
  } while (performance.now() - drainStarted < 25000);
  report.pdf = {states, drain_wait_ms: Math.round(performance.now() - drainStarted)};
  if (states.queued || states.extracting || states.failed || !states.needs_review) gateFailed = true;
}
if (includeHistory) {
  const { measureHistory } = await import("./p1-load-history.mjs");
  report.history = await measureHistory({ sql, request, send, fixture: actors[0], specification: study, summarize });
}
report.sql = JSON.parse(sql(`select coalesce(json_agg(q),'[]') from (
  select queryid::text, calls, round(total_exec_time::numeric,2) as total_ms,
  round(mean_exec_time::numeric,3) as mean_ms, rows, shared_blks_hit, shared_blks_read, temp_blks_written
  from pg_stat_statements where dbid=(select oid from pg_database where datname=current_database())
  order by total_exec_time desc limit 20) q;`));
await writeFile(`${env.REPET_P1_RUN_DIR}/report.json`, JSON.stringify(report, null, 2) + "\n", {mode: 0o600});
console.log(JSON.stringify(report, null, 2));
if (gateFailed) process.exitCode = 1;
