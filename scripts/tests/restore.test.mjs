import test from "node:test";
import assert from "node:assert/strict";
import {
  copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync,
  readdirSync, rmSync, statSync, symlinkSync, writeFileSync,
} from "node:fs";
import {dirname, join, resolve} from "node:path";
import {fileURLToPath} from "node:url";
import {spawnSync} from "node:child_process";

// Offline orchestration only: SQL, archive/manifest and private-object validation
// are independent helper checks. "stage" and "verify" model helper outcomes.
const repository = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const oldOID = "41001";
const candidateOID = "41002";
const oldContents = "private original contents\n";
const newContents = "private restored contents\n";
const newObjectKey = "a".repeat(64);
const dump = "synthetic dump; not a PostgreSQL archive\n";
const archive = "not an archive; staging is modeled\n";
const manifest = JSON.stringify({fixture: "not a real helper manifest"});
const signingKey = Buffer.alloc(32, 1).toString("base64") + "\n";

// Serialized into a standalone fake executable's program in each fixture.
// No command is ever forwarded to Docker, PostgreSQL, a helper, or a shell.
function fakeDocker() {
  const fs = require("node:fs");
  const path = require("node:path");
  const assert = require("node:assert/strict");
  const stateFile = process.env.RESTORE_TEST_STATE;
  const state = JSON.parse(fs.readFileSync(stateFile, "utf8"));
  const args = process.argv.slice(2);
  const need = (condition, message) => assert.ok(condition, message);
  const equal = (actual, expected) => assert.deepEqual(actual, expected);
  const normalized = text => text.trim().replace(/\s+/g, " ");
  const local = name => {
    need(/^\/private\/(?:objects|\.(?:restore|before)-[\w-]+)(?:\/(?:objects|failed-objects))?$/.test(name),
      `unmodeled private path: ${name}`);
    return path.join(state.root, name.slice(1));
  };
  const event = (action, details = {}) => state.events.push({
    action, ...details,
    liveOID: state.databases.repet?.oid ?? null,
    liveObjects: fs.existsSync(local("/private/objects")),
    running: [...state.running],
  });
  const fault = point => {
    if (state.mode !== point || state.injected) return false;
    state.injected = true;
    event("fault", {point});
    process.stderr.write(`injected ${point}\n`);
    return true;
  };
  const db = name => {
    need(Object.hasOwn(state.databases, name), `unknown database: ${name}`);
    return state.databases[name];
  };
  const run = () => {
    state.calls.push(args);
    equal(args.slice(0, 5), ["compose", "--env-file", ".env.test", "-f", "compose.test.yml"]);
    const command = args.slice(5);
    if (command[0] === "config") {
      equal(command, ["config", "--quiet"]);
      event("config");
      return 0;
    }
    if (command[0] === "ps") {
      equal(command, ["ps", "--status", "running", "--services"]);
      event("ps");
      if (fault("psfail")) return 42;
      process.stdout.write(state.running.join("\n") + (state.running.length ? "\n" : ""));
      return 0;
    }
    if (command[0] === "stop") {
      equal(command, ["stop", "proxy", "web", "api"]);
      if (state.injected && state.recoveryFailure === "stop") {
        event("recovery-stop-failed");
        return 43;
      }
      state.running = [];
      event("stop");
      return 0;
    }
    if (command[0] === "start") {
      equal(command.slice(0, 4), ["start", "--wait", "--wait-timeout", "240"]);
      need(command.length === 5 && ["api", "web", "proxy"].includes(command[4]), "unmodeled start");
      const service = command[4];
      event("start", {service});
      if (service === state.failService && fault("activationstartupfail")) return 42;
      if (state.injected && state.recoveryFailure === "start" && service === state.failService) return 43;
      need(db("repet").allowConnections, "cannot activate a database with connections disabled");
      need(fs.existsSync(local("/private/objects")), "cannot activate without private objects");
      if (!state.running.includes(service)) state.running.push(service);
      return 0;
    }
    const backupClient = ["run", "--rm", "--no-deps", "-T", "db-backup-client"];
    const restoreClient = ["run", "--rm", "--no-deps", "-T", "db-restore-client"];
    const timedRestoreClient = [...restoreClient.slice(0, -1), "-e", "PGOPTIONS=-c lock_timeout=5s -c statement_timeout=30s", "db-restore-client"];
    if (command[0] === "run" && (command[4] === "db-backup-client" || command[4] === "db-restore-client" || command[6] === "db-restore-client")) {
      const tool = command[4] === "-e" ? command[7] : command[5];
      if (tool === "pg_dump") {
        equal(command, [...backupClient, "pg_dump", "-d", "repet", "--format=custom", "--no-owner", "--no-acl"]);
        equal(state.running, []);
        event("pg_dump");
        if (fault("pgdumpfail")) return 42;
        process.stdout.write(state.dump);
        return 0;
      }
      if (tool === "createdb") {
        equal(command.slice(0, 9), [...restoreClient, "createdb", "--maintenance-db=postgres", "-T", "template0"]);
        need(command.length === 10 && /^repet_restore_\d{8}T\d{6}Z_\d+$/.test(command[9]), "unsafe staging DB");
        state.stageDB = command[9];
        need(!Object.hasOwn(state.databases, state.stageDB), "staging DB already exists");
        state.databases[state.stageDB] = {oid: "41002", data: "empty", allowConnections: true};
        event("createdb", {database: state.stageDB});
        return 0;
      }
      if (tool === "pg_restore") {
        equal(command, [...restoreClient, "pg_restore", "-d", state.stageDB, "--role=repet_migrate",
          "--single-transaction", "--exit-on-error", "--no-owner", "--no-acl"]);
        need(state.stageDB !== "repet", "pg_restore must never target live DB");
        equal(fs.readFileSync(0, "utf8"), state.dump);
        event("pg_restore", {database: state.stageDB});
        if (fault("pgrestorefail")) return 42;
        db(state.stageDB).data = "restored";
        return 0;
      }
      if (tool === "psql") {
        if (command[4] === "db-restore-client") {
          const staging = [...restoreClient, "psql", "-X", "-d", state.stageDB, "-v", "ON_ERROR_STOP=1", "-q"];
          if (command.includes("-f")) {
            equal(command, [...staging, "-c", "set role repet_migrate", "-f", "/opt/repet/postgres/grants.sql"]);
            equal(db(state.stageDB).data, "migrated");
          } else {
            equal(command, staging);
            equal(normalized(fs.readFileSync(0, "utf8")), normalized(`
              REVOKE ALL ON DATABASE "${state.stageDB}" FROM public;
              GRANT CONNECT, CREATE ON DATABASE "${state.stageDB}" TO repet_migrate;
              GRANT CONNECT ON DATABASE "${state.stageDB}" TO repet_runtime,repet_backup;
              ALTER SCHEMA public OWNER TO repet_migrate;
            `));
          }
          return 0;
        }
        const prefix = [...timedRestoreClient, "psql", "-X", "-d", "postgres", "-v", "ON_ERROR_STOP=1", "-qAt"];
        equal(command.slice(0, prefix.length), prefix);
        if (command.length === prefix.length + 2) {
          equal(command[prefix.length], "-c");
          const sql = command.at(-1);
          const query = /^select oid from pg_database where datname='([\w]+)'( and datallowconn)?$/.exec(sql);
          if (query) {
            need(["repet", state.stageDB].includes(query[1]) || /^repet_before_\d{8}T\d{6}Z_\d+$/.test(query[1]),
              "unmodeled OID query");
            const database = state.databases[query[1]];
            const oid = !query[2] || database?.allowConnections ? database?.oid ?? "" : "";
            event("oid-query", {database: query[1], oid});
            process.stdout.write(`${oid}\n`);
            return 0;
          }
          equal(sql, "ALTER DATABASE repet WITH ALLOW_CONNECTIONS true");
          db("repet").allowConnections = true;
          event("allow-connections");
          return 0;
        }
        equal(command.length, prefix.length);
        const sql = normalized(fs.readFileSync(0, "utf8"));
        const previous = /ALTER DATABASE repet RENAME TO "(repet_before_\d{8}T\d{6}Z_\d+)";/.exec(sql);
        if (previous) {
          const name = previous[1];
          equal(sql, normalized(`
            BEGIN;
            ALTER DATABASE repet WITH ALLOW_CONNECTIONS false;
            ALTER DATABASE "${state.stageDB}" WITH ALLOW_CONNECTIONS false;
            ALTER DATABASE repet RENAME TO "${name}";
            ALTER DATABASE "${state.stageDB}" RENAME TO repet;
            COMMIT;
          `));
          event("database-commit-attempt");
          if (fault("dbbeforecommitfail")) return 42;
          need(!Object.hasOwn(state.databases, name), "previous database would be overwritten");
          const original = db("repet");
          const candidate = db(state.stageDB);
          original.allowConnections = false;
          candidate.allowConnections = false;
          state.previousDB = name;
          state.databases[name] = original;
          state.databases.repet = candidate;
          delete state.databases[state.stageDB];
          event("database-commit");
          // Server committed, but the client sees a nonzero exit (lost reply).
          if (fault("dbcommitfail")) return 42;
          return 0;
        }
        need(state.previousDB, "rollback without a previous database");
        equal(sql, normalized(`
          BEGIN;
          ALTER DATABASE repet WITH ALLOW_CONNECTIONS false;
          ALTER DATABASE "${state.previousDB}" WITH ALLOW_CONNECTIONS false;
          ALTER DATABASE repet RENAME TO "${state.stageDB}";
          ALTER DATABASE "${state.previousDB}" RENAME TO repet;
          COMMIT;
        `));
        const failed = db("repet");
        const original = db(state.previousDB);
        failed.allowConnections = false;
        original.allowConnections = false;
        state.databases[state.stageDB] = failed;
        state.databases.repet = original;
        delete state.databases[state.previousDB];
        event("database-rollback");
        return 0;
      }
      throw new Error(`unmodeled database client: ${tool}`);
    }
    if (command[0] === "run") {
      equal(command.slice(0, 4), ["run", "--rm", "--no-deps", "-T"]);
      if (command[5] === "tar") {
        equal(command, ["run", "--rm", "--no-deps", "-T", "--entrypoint", "tar", "api", "-C", "/private", "-cf", "-", "objects"]);
        equal(state.running, []);
        event("archive");
        if (fault("archivefail")) return 42;
        process.stdout.write(state.archive);
        return 0;
      }
      if (command[5] === "/app/backup-tool" && command[7] === "manifest") {
        equal(command, ["run", "--rm", "--no-deps", "-T", "--entrypoint", "/app/backup-tool", "api",
          "manifest", "--key-stdin", "--database-bytes", String(Buffer.byteLength(state.dump))]);
        equal(fs.readFileSync(0, "utf8"), state.signingKey + state.dump + state.archive);
        event("manifest");
        if (fault("manifestfail")) return 42;
        process.stdout.write(state.manifest);
        return 0;
      }
      if (command[5] === "/app/backup-tool" && command[7] === "verify") {
        equal(command, ["run", "--rm", "--no-deps", "-T", "--entrypoint", "/app/backup-tool", "api",
          "verify", "--manifest-bytes", String(Buffer.byteLength(state.manifest)),
          "--database-bytes", String(Buffer.byteLength(state.dump))]);
        equal(fs.readFileSync(0, "utf8"), state.signingKey + state.manifest + state.dump + state.archive);
        event("verify");
        return fault("verifyfail") ? 42 : 0;
      }
      if (command[5] === "/app/backup-tool" && command[7] === "stage") {
        equal(command, ["run", "--rm", "--no-deps", "-T", "--entrypoint", "/app/backup-tool", "api",
          "stage", "--destination", command[9], "--database-bytes", String(Buffer.byteLength(state.dump)),
          "--manifest-bytes", String(Buffer.byteLength(state.manifest)), "--key-stdin"]);
        need(/^\/private\/\.restore-\d{8}T\d{6}Z_\d+$/.test(command[9]), "unsafe staging directory");
        state.stageDir = command[9];
        equal(fs.readFileSync(0, "utf8"), state.signingKey + state.manifest + state.dump + state.archive);
        event("stage", {destination: state.stageDir});
        if (fault("stagearchivefail")) return 42;
        const objects = local(`${state.stageDir}/objects`);
        fs.mkdirSync(objects, {recursive: true, mode: 0o700});
        fs.writeFileSync(path.join(objects, state.newObjectKey), state.newContents, {mode: 0o600});
        if (state.replaceDump) fs.writeFileSync(path.join(state.bundle, "database.dump"), "different dump\n");
        process.stdout.write(fault("shortoutput") ? state.dump.slice(0, -1) : state.dump);
        return 0;
      }
      if (command[4] === "db-maintenance" && command[5] === "restore-deletions") {
        equal(command, ["run", "--rm", "--no-deps", "-T", "db-maintenance",
          "restore-deletions", "--database", state.stageDB]);
        equal(state.running, []);
        event("replay-deletions", {database: state.stageDB});
        if (fault("deletionreplayfail")) return 42;
        return 0;
      }
      if (command[4] === "db-maintenance") {
        const objects = `${state.stageDir}/objects`;
        equal(command, ["run", "--rm", "--no-deps", "-T", "db-maintenance",
          "migrate", "--database", state.stageDB, "--objects", objects]);
        event("migrate", {database: state.stageDB});
        if (fault("migrationfail")) return 42;
        db(state.stageDB).data = "migrated";
        need(fs.statSync(local(objects)).isDirectory(), "must verify staged objects directory");
        event("object-validation", {objects});
        if (fault("objectvalidationfail")) return 42;
        return 0;
      }
      equal(command.slice(0, 8), ["run", "--rm", "--no-deps", "-T", "--entrypoint", "sh", "api", "-ec"]);
      equal(command.length, 12);
      equal(command[9], "sh");
      const previous = command[10];
      const candidate = command[11];
      need(/^\/private\/\.before-\d{8}T\d{6}Z_\d+$/.test(previous), "unsafe previous files directory");
      equal(candidate, state.stageDir);
      state.previousDir = previous;
      const script = normalized(command[8]);
      if (script.startsWith('test ! -e "$1"')) {
        if (fault("filepreflightfail")) return 42;
        need(!fs.existsSync(local(previous)), "previous files would be overwritten");
        need(fs.statSync(local("/private/objects")).isDirectory(), "missing live objects");
        need(fs.statSync(local(`${candidate}/objects`)).isDirectory(), "missing staged objects");
        event("file-preflight");
        return 0;
      }
      const promotion = normalized(`
        previous="$1"; candidate="$2"
        test ! -e "$previous" && test ! -L "$previous" || exit 1
        test -d /private/objects && test ! -L /private/objects || exit 1
        test -d "$candidate/objects" && test ! -L "$candidate/objects" || exit 1
        mv /private/objects "$previous"
        mv "$candidate/objects" /private/objects
      `);
      if (script === promotion) {
        need(!fs.existsSync(local(previous)), "previous files would be overwritten");
        need(fs.statSync(local("/private/objects")).isDirectory(), "missing live objects");
        need(fs.statSync(local(`${candidate}/objects`)).isDirectory(), "missing staged objects");
        fs.renameSync(local("/private/objects"), local(previous));
        event("file-retain", {previous});
        if (fault("filepromotionhalfwayfail")) return 42;
        fs.renameSync(local(`${candidate}/objects`), local("/private/objects"));
        event("file-promote");
        return 0;
      }
      equal(script, normalized(`
        previous="$1"; candidate="$2"; live=/private/objects
        test ! -L "$previous" && test ! -L "$live" || exit 1
        if [ -d "$previous" ]; then
          if [ -e "$live" ]; then
            test -d "$live" && test -d "$candidate" && test ! -L "$candidate" || exit 1
            test ! -e "$candidate/failed-objects" && test ! -L "$candidate/failed-objects" || exit 1
            mv "$live" "$candidate/failed-objects"
          fi
          mv "$previous" "$live"
        else
          test ! -e "$previous" && test -d "$candidate/objects" && test ! -L "$candidate/objects" || exit 1
        fi
        test -d "$live"
      `));
      if (fs.existsSync(local(previous))) {
        if (fs.existsSync(local("/private/objects"))) {
          fs.renameSync(local("/private/objects"), local(`${candidate}/failed-objects`));
          event("file-quarantine");
        }
        fs.renameSync(local(previous), local("/private/objects"));
      }
      event("file-rollback");
      return 0;
    }
    throw new Error(`unmodeled compose command: ${JSON.stringify(command)}`);
  };
  try {
    process.exitCode = run();
  } catch (error) {
    state.violations.push(String(error.stack));
    event("unmodeled");
    process.stderr.write(`UNMODELED DOCKER COMMAND: ${error.stack}\n`);
    process.exitCode = 99;
  } finally {
    fs.writeFileSync(stateFile, JSON.stringify(state), {mode: 0o600});
  }
}

function fixture(t, mode = "success", options = {}) {
  mkdirSync(join(repository, "tmp"), {recursive: true});
  const root = mkdtempSync(join(repository, "tmp", "restore offline-"));
  t.after(() => rmSync(root, {recursive: true, force: true}));
  const bin = join(root, "fake-bin");
  const bundle = join(root, "backups", "trusted bundle");
  for (const dir of [bin, bundle, join(root, "scripts"), join(root, "private", "objects", "nested")]) {
    mkdirSync(dir, {recursive: true, mode: 0o700});
  }
  for (const script of ["server-backup.sh", "server-backup-offsite.sh", "server-restore.sh"]) {
    copyFileSync(join(repository, "scripts", script), join(root, "scripts", script));
  }
  writeFileSync(join(bundle, "database.dump"), dump, {mode: 0o600});
  writeFileSync(join(bundle, "objects.tar.gz"), archive, {mode: 0o600});
  writeFileSync(join(bundle, "manifest.json"), manifest, {mode: 0o600});
  writeFileSync(join(root, "private", "objects", "nested", "original.txt"), oldContents, {mode: 0o600});
  writeFileSync(join(root, ".env.test"), "# Synthetic; no credentials\n", {mode: 0o600});
  writeFileSync(join(root, "signing-key"), signingKey, {mode: 0o600});
  writeFileSync(join(root, "compose.test.yml"), "# Never read by Docker\n", {mode: 0o600});
  const stateFile = join(root, "model.json");
  const program = join(root, "fake-docker.cjs");
  writeFileSync(program, `(${fakeDocker.toString()})();\n`, {mode: 0o600});
  writeFileSync(join(bin, "docker"), '#!/bin/sh\nexec "$RESTORE_TEST_NODE" "$RESTORE_TEST_DOCKER_PROGRAM" "$@"\n', {mode: 0o700});
  // Archive bytes are synthetic here. The native rehearsal exercises real gzip.
  writeFileSync(join(bin, "gzip"), '#!/bin/sh\ntest "$1" = -c && exec cat "$2"\n', {mode: 0o700});
  // Use a closed PATH: even a missing fake cannot find the host's real Docker or restic.
  for (const tool of ["sh", "dirname", "mkdir", "rmdir", "date", "cat", "wc", "rm", "mv", "awk", "grep"]) {
    const executable = [join("/bin", tool), join("/usr/bin", tool)].find(existsSync);
    assert.ok(executable, `required local shell utility: ${tool}`);
    symlinkSync(executable, join(bin, tool));
  }
  const initialRunning = options.running ?? ["proxy", "web", "api"];
  writeFileSync(stateFile, JSON.stringify({
    root, bundle, mode, failService: options.failService ?? "web", injected: false,
    dump, archive, manifest, signingKey, newContents, newObjectKey, replaceDump: options.replaceDump, recoveryFailure: options.recoveryFailure,
    databases: {repet: {oid: oldOID, data: "original", allowConnections: options.allowConnections ?? true}},
    running: initialRunning, calls: [], events: [], violations: [],
  }), {mode: 0o600});
  const env = {
    PATH: bin, HOME: root, LC_ALL: "C", TZ: "UTC",
    REPET_ENV_FILE: ".env.test", REPET_COMPOSE_FILE: "compose.test.yml", REPET_BACKUP_SIGNING_KEY_FILE: "signing-key",
    RESTORE_TEST_STATE: stateFile, RESTORE_TEST_NODE: process.execPath,
    RESTORE_TEST_DOCKER_PROGRAM: program,
  };
  return {
    root, bundle, env, bin, initialRunning,
    state: () => JSON.parse(readFileSync(stateFile, "utf8")),
    run(args = [bundle, "--confirm-replace-data"], script = "server-restore.sh") {
      const result = spawnSync("/bin/sh", [`scripts/${script}`, ...args], {
        cwd: root, env, encoding: "utf8", timeout: 60_000, maxBuffer: 1024 * 1024,
      });
      assert.ifError(result.error);
      assert.equal(result.signal, null, result.stderr);
      const state = this.state();
      assert.deepEqual(state.violations, [], `fake Docker model rejected the script:\n${result.stderr}`);
      return {...this, result, state, events: state.events};
    },
  };
}

for (const mode of ["new backup", "retry", "verifyfail", "symlink", "missing-key"]) {
  test(`offsite ${mode} invokes restic only after verification`, t => {
    const f = fixture(t, mode);
    const name = "20261203T031500Z-42";
    const bundle = `backups/${name}`;
    if (mode !== "new backup") {
      mkdirSync(join(f.root, bundle));
      for (const file of ["database.dump", "objects.tar.gz", "manifest.json"]) {
        if (mode === "symlink" && file === "objects.tar.gz") {
          symlinkSync(join(f.bundle, file), join(f.root, bundle, file));
        } else {
          copyFileSync(join(f.bundle, file), join(f.root, bundle, file));
        }
      }
    }
    writeFileSync(join(f.bin, "restic"), '#!/bin/sh\nprintf "%s\\n" "$@" > restic-args\n', {mode: 0o700});
    Object.assign(f.env, {RESTIC_REPOSITORY_FILE: ".env.test", RESTIC_PASSWORD_FILE: ".env.test"});
    if (mode === "missing-key") delete f.env.REPET_BACKUP_SIGNING_KEY_FILE;
    const run = f.run(mode === "new backup" ? [] : [bundle], "server-backup-offsite.sh");
    if (mode === "new backup" || mode === "retry") {
      assert.equal(run.result.status, 0, run.result.stderr);
      const publishedBundle = mode === "new backup" ? run.result.stdout.trim().split(" ").at(-1) : bundle;
      assert.equal(actions(run, "verify").length, 1);
      if (mode === "new backup") assertSequence(run, ["manifest", "verify"]);
      assert.deepEqual(readFileSync(join(run.root, "restic-args"), "utf8").trim().split("\n"),
        ["backup", "--force", "--tag", "repet", "--tag", publishedBundle.slice("backups/".length), "--", publishedBundle]);
    } else {
      assert.notEqual(run.result.status, 0);
      assert.equal(existsSync(join(run.root, "restic-args")), false);
      assert.equal(actions(run, "verify").length, mode === "verifyfail" ? 1 : 0);
    }
  });
}

function restore(t, mode, options) {
  const run = fixture(t, mode, options).run();
  assert.equal(existsSync(join(run.root, "backups", ".maintenance.lock")), false, "maintenance lock released");
  return run;
}

function actions(run, action) {
  return run.events.filter(event => event.action === action);
}

function assertSequence(run, expected) {
  let cursor = -1;
  for (const action of expected) {
    cursor = run.events.findIndex((event, index) => index > cursor && event.action === action);
    assert.notEqual(cursor, -1, `missing ordered ${action}: ${run.events.map(event => event.action).join(", ")}`);
  }
}

function assertOriginal(run) {
  assert.deepEqual(run.state.databases.repet, {oid: oldOID, data: "original", allowConnections: true});
  assert.equal(readFileSync(join(run.root, "private", "objects", "nested", "original.txt"), "utf8"), oldContents);
  assert.equal(existsSync(join(run.root, "private", "objects", newObjectKey)), false);
  assert.deepEqual([...run.state.running].sort(), [...run.initialRunning].sort());
}

function assertInjected(run, mode) {
  assert.notEqual(run.result.status, 0, run.result.stderr);
  assert.equal(run.state.injected, true, `fault ${mode} was actually reached`);
  assert.deepEqual(actions(run, "fault").map(event => event.point), [mode]);
  assert.equal(run.result.stdout.includes("Restore activated."), false);
}

function assertRecovery(run, oid) {
  const failureIndex = run.events.findIndex(event => event.action === "fault");
  const recoveryEvents = run.events.slice(failureIndex + 1);
  const query = recoveryEvents.findIndex(event => event.action === "oid-query");
  assert.ok(query >= 0, "recovery queries the live database OID after the failure");
  assert.equal(recoveryEvents[query].database, "repet");
  assert.equal(recoveryEvents[query].oid, oid);
  const rollback = recoveryEvents.findIndex(event => event.action === "database-rollback");
  if (oid === candidateOID) assert.ok(rollback > query, "OID query precedes database rollback");
  assertSequence(run, ["fault", "stop", "oid-query", "file-rollback", "start"]);
  for (const start of recoveryEvents.filter(event => event.action === "start")) {
    assert.equal(start.liveOID, oldOID, "restart uses the original DB");
    assert.equal(start.liveObjects, true, "restart has live private files");
  }
  assert.match(run.result.stderr, /rolling back/);
  assert.doesNotMatch(run.result.stderr, /Automatic recovery incomplete/);
  assertOriginal(run);
}

for (const mode of ["stagearchivefail", "pgrestorefail", "migrationfail", "objectvalidationfail"]) {
  test(`${mode}: fail before stopping services or changing live data (modeled stage)`, t => {
    const run = restore(t, mode);
    assertInjected(run, mode);
    assertOriginal(run);
    for (const action of ["stop", "start", "database-commit", "database-rollback", "file-retain", "file-promote", "file-rollback"]) {
      assert.equal(actions(run, action).length, 0, `no ${action} before preparation succeeds`);
    }
    const preparation = ["stage", "createdb", "pg_restore", "migrate", "object-validation"];
    const last = {stagearchivefail: 0, pgrestorefail: 2, migrationfail: 3, objectvalidationfail: 4}[mode];
    assertSequence(run, [...preparation.slice(0, last + 1), "fault"]);
    for (const action of preparation.slice(last + 1)) assert.equal(actions(run, action).length, 0);
    for (const event of run.events) {
      assert.equal(event.liveOID, oldOID);
      assert.equal(event.liveObjects, true);
      assert.deepEqual(event.running, run.initialRunning);
    }
    assert.doesNotMatch(run.result.stderr, /rolling back/);
  });
}

test("pg_restore uses stdin and a new DB, single transaction, no clean/create/live target", t => {
  const run = restore(t, "success");
  assert.equal(run.result.status, 0, run.result.stderr);
  const calls = run.state.calls.filter(args => args.includes("pg_restore"));
  assert.equal(calls.length, 1);
  const args = calls[0].slice(5);
  assert.ok(args.includes("--single-transaction"));
  assert.ok(args.includes("--exit-on-error"));
  for (const flag of ["--clean", "-c", "--create", "-C"]) assert.equal(args.includes(flag), false);
  const database = args[args.indexOf("-d") + 1];
  assert.match(database, /^repet_restore_/);
  assert.notEqual(database, "repet");
  assertSequence(run, ["stage", "createdb", "pg_restore", "migrate", "object-validation", "oid-query", "oid-query", "stop", "database-commit"]);
});

test("restore uses the verified dump even if the source path is replaced after validation", t => {
  const run = restore(t, "success", {replaceDump: true});
  assert.equal(run.result.status, 0, run.result.stderr);
  assert.equal(readFileSync(join(run.bundle, "database.dump"), "utf8"), "different dump\n");
  assert.equal(actions(run, "pg_restore").length, 1);
});

for (const mode of ["shortoutput", "filepreflightfail", "psfail"]) {
  test(`${mode}: restore leaves the original database and services untouched`, t => {
    const run = restore(t, mode);
    assertInjected(run, mode);
    assertOriginal(run);
    assert.equal(actions(run, "stop").length, 0);
    assert.equal(actions(run, "start").length, 0);
    if (mode === "shortoutput") assert.equal(actions(run, "createdb").length, 0);
  });
}

test("an intentionally disabled original database is not enabled or replaced", t => {
  const run = restore(t, "success", {running: [], allowConnections: false});
  assert.equal(run.result.status, 1);
  assert.match(run.result.stderr, /does not allow connections/);
  assert.deepEqual(run.state.databases.repet, {oid: oldOID, data: "original", allowConnections: false});
  for (const action of ["stop", "database-commit", "allow-connections", "start"]) {
    assert.equal(actions(run, action).length, 0, action);
  }
});

for (const recoveryFailure of ["stop", "start"]) {
  test(`failed recovery ${recoveryFailure} retains the lock and never opens the proxy`, t => {
    const run = fixture(t, "activationstartupfail", {recoveryFailure}).run();
    assertInjected(run, "activationstartupfail");
    assert.deepEqual(run.state.running, recoveryFailure === "stop" ? ["api"] : []);
    assert.equal(actions(run, "start").some(event => event.service === "proxy"), false);
    assert.match(run.result.stderr, /Automatic recovery incomplete/);
    assert.ok(existsSync(join(run.root, "backups", ".maintenance.lock")));
    if (recoveryFailure === "stop") {
      assert.equal(actions(run, "database-rollback").length, 0);
      assert.equal(actions(run, "file-rollback").length, 0);
    }
  });
}

test("ambiguous nonzero exit after rename COMMIT: query OID and reverse the committed swap", t => {
  const run = restore(t, "dbcommitfail");
  assertInjected(run, "dbcommitfail");
  assert.equal(actions(run, "fault")[0].liveOID, candidateOID, "commit happened despite failure exit");
  assertRecovery(run, candidateOID);
  assertSequence(run, ["database-commit", "fault", "oid-query", "database-rollback", "file-rollback", "start"]);
  assert.equal(actions(run, "file-retain").length, 0, "promotion was never reached");
  assert.equal(run.state.databases[run.state.stageDB].oid, candidateOID, "candidate is not deleted");
});

test("rename transaction failure before commit: OID prevents an unnecessary reverse swap", t => {
  const run = restore(t, "dbbeforecommitfail");
  assertInjected(run, "dbbeforecommitfail");
  assertRecovery(run, oldOID);
  assert.equal(actions(run, "database-commit").length, 0);
  assert.equal(actions(run, "database-rollback").length, 0);
  assert.equal(run.state.databases[run.state.stageDB].oid, candidateOID);
});

test("file promotion fails between renames: keep old objects and roll back the DB", t => {
  const run = restore(t, "filepromotionhalfwayfail");
  assertInjected(run, "filepromotionhalfwayfail");
  const failure = actions(run, "fault")[0];
  assert.equal(failure.liveOID, candidateOID);
  assert.equal(failure.liveObjects, false, "old objects moved aside before the second rename failed");
  assertRecovery(run, candidateOID);
  assertSequence(run, ["database-commit", "file-retain", "fault", "database-rollback", "file-rollback", "start"]);
  assert.equal(actions(run, "file-promote").length, 0);
  assert.equal(actions(run, "file-quarantine").length, 0, "no new live objects to move aside");
  assert.equal(readFileSync(join(run.root, run.state.stageDir, "objects", newObjectKey), "utf8"), newContents);
  assert.equal(run.state.databases[run.state.stageDB].oid, candidateOID);
});

for (const failService of ["api", "web", "proxy"]) {
  test(`activation start failure at ${failService}: restore original DB/files and restart original services`, t => {
    const run = restore(t, "activationstartupfail", {failService});
    assertInjected(run, "activationstartupfail");
    assertRecovery(run, candidateOID);
    assertSequence(run, ["file-promote", "allow-connections", "start", "fault", "database-rollback", "file-quarantine", "file-rollback", "start"]);
    assert.equal(readFileSync(join(run.root, run.state.stageDir, "failed-objects", newObjectKey), "utf8"), newContents);
    const failureIndex = run.events.findIndex(event => event.action === "fault");
    assert.deepEqual(run.events.slice(failureIndex + 1).filter(event => event.action === "start").map(event => event.service), ["api", "web", "proxy"]);
  });
}

test("successful activation retains the previous DB by OID and all previous private files", t => {
  const run = restore(t, "success");
  assert.equal(run.result.status, 0, run.result.stderr);
  assert.match(run.result.stderr, /^Restore cutover: [0-9]+ seconds\n$/);
  assert.equal(run.state.injected, false);
  assert.deepEqual(run.state.databases.repet, {oid: candidateOID, data: "migrated", allowConnections: true});
  assert.deepEqual(run.state.databases[run.state.previousDB], {oid: oldOID, data: "original", allowConnections: false});
  assert.equal(Object.keys(run.state.databases).length, 2, "neither database is dropped");
  assert.equal(readFileSync(join(run.root, run.state.previousDir, "nested", "original.txt"), "utf8"), oldContents);
  assert.equal(readFileSync(join(run.root, "private", "objects", newObjectKey), "utf8"), newContents);
  assert.equal(existsSync(join(run.root, "private", "objects", "nested", "original.txt")), false);
  assert.deepEqual(run.state.running, ["api", "web", "proxy"]);
  assert.equal(actions(run, "database-rollback").length, 0);
  assert.equal(actions(run, "file-rollback").length, 0);
  assertSequence(run, ["migrate", "object-validation", "stop", "database-commit", "file-retain", "file-promote", "allow-connections", "start"]);
  for (const start of actions(run, "start")) {
    assert.equal(start.liveOID, candidateOID);
    assert.equal(start.liveObjects, true);
  }
  const logs = readdirSync(join(run.root, "backups")).filter(name => /^restore-.*\.log$/.test(name));
  assert.equal(logs.length, 1);
  const journalPath = join(run.root, "backups", logs[0]);
  const journal = readFileSync(journalPath, "utf8");
  for (const line of [
    `stage_database=${run.state.stageDB}`, `previous_database=${run.state.previousDB}`,
    `stage_files=${run.state.stageDir}`, `previous_files=${run.state.previousDir}`,
    `previous_oid=${oldOID}`, `stage_oid=${candidateOID}`, "prepared=true", "confirmed_erasures_applied=true", "activated=true",
  ]) assert.ok(journal.split("\n").includes(line), `journal records ${line}`);
  assert.equal(statSync(journalPath).mode & 0o777, 0o600);
  assert.match(run.result.stdout, /Restore activated\. Previous database: repet_before_/);
  assert.ok(run.result.stdout.includes(run.state.previousDir));
});

for (const running of [["api", "web"], []]) {
  test(`successful activation restarts only initially running services: ${running.join(",") || "none"}`, t => {
    const run = restore(t, "success", {running});
    assert.equal(run.result.status, 0, run.result.stderr);
    assert.deepEqual(actions(run, "start").map(event => event.service), running);
    assert.deepEqual(run.state.running, running);
  });
}

test("rollback also restarts only initially running services", t => {
  const run = restore(t, "activationstartupfail", {running: ["web"], failService: "web"});
  assertInjected(run, "activationstartupfail");
  assertRecovery(run, candidateOID);
  assert.deepEqual(actions(run, "start").map(event => event.service), ["web", "web"]);
});

test("explicit replacement confirmation is required before any Docker call", t => {
  const f = fixture(t);
  for (const args of [[], [f.bundle], [f.bundle, "--wrong-confirmation"]]) {
    const run = f.run(args);
    assert.equal(run.result.status, 1);
    assert.match(run.result.stderr, /Usage:/);
    assert.deepEqual(run.state.calls, []);
    assertOriginal(run);
  }
});

for (const name of ["database.dump", "objects.tar.gz", "manifest.json"]) {
  test(`missing ${name} fails before Docker and live changes`, t => {
    const f = fixture(t);
    rmSync(join(f.bundle, name));
    const run = f.run();
    assert.equal(run.result.status, 1);
    assert.deepEqual(run.state.calls, []);
    assertOriginal(run);
    assert.equal(existsSync(join(run.root, "backups", ".maintenance.lock")), false);
  });
}

test("an existing maintenance lock is preserved and prevents all Docker calls", t => {
  const f = fixture(t);
  const lock = join(f.root, "backups", ".maintenance.lock");
  mkdirSync(lock);
  writeFileSync(join(lock, "owner"), "another operation\n");
  const run = f.run();
  assert.equal(run.result.status, 1);
  assert.match(run.result.stderr, /maintenance lock/);
  assert.deepEqual(run.state.calls, []);
  assertOriginal(run);
  assert.equal(readFileSync(join(lock, "owner"), "utf8"), "another operation\n");
});

test("fake Docker fails closed for unmodeled commands and never invokes host Docker", t => {
  const f = fixture(t);
  const result = spawnSync(join(f.bin, "docker"), ["compose", "--env-file", ".env.test", "-f", "compose.test.yml", "rm", "--force", "postgres"], {
    cwd: f.root, env: f.env, encoding: "utf8", timeout: 5000,
  });
  assert.ifError(result.error);
  assert.equal(result.status, 99);
  assert.match(result.stderr, /UNMODELED DOCKER COMMAND/);
  const state = f.state();
  assert.equal(state.violations.length, 1);
  assert.equal(state.calls.length, 1);
  assert.equal(state.databases.repet.oid, oldOID);
});

for (const mode of ["success", "pgdumpfail", "archivefail", "manifestfail", "psfail"]) {
  test(`backup ${mode}: publishes only a private complete bundle and restores service state`, t => {
    const run = fixture(t, mode, {running: ["api", "web"]}).run([], "server-backup.sh");
    const backups = join(run.root, "backups");
    assert.equal(existsSync(join(backups, ".maintenance.lock")), false);
    assert.deepEqual(run.state.running, run.initialRunning);
    const entries = readdirSync(backups).filter(name => name !== "trusted bundle");
    if (mode !== "success") {
      assertInjected(run, mode);
      assert.deepEqual(entries, []);
      if (mode === "psfail") assert.equal(actions(run, "stop").length, 0);
      return;
    }
    assert.equal(run.result.status, 0, run.result.stderr);
    assertSequence(run, ["stop", "pg_dump", "archive", "start", "start", "manifest"]);
    assert.equal(entries.length, 1);
    const bundle = join(backups, entries[0]);
    assert.equal(statSync(bundle).mode & 0o777, 0o700);
    for (const [name, value] of Object.entries({"database.dump": dump, "objects.tar.gz": archive, "manifest.json": manifest})) {
      const file = join(bundle, name);
      assert.equal(statSync(file).mode & 0o777, 0o600);
      assert.equal(readFileSync(file, "utf8"), value);
    }
  });
}
