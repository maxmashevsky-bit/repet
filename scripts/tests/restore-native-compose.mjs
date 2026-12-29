#!/usr/bin/env node
import assert from "node:assert/strict";
import { readFileSync, writeFileSync, existsSync, rmSync } from "node:fs";
import { join } from "node:path";
import { spawnSync } from "node:child_process";

// Rehearsal adapter: real system operations, simulated Compose service lifecycle.
const { REPET_NATIVE_ROOT: root, REPET_NATIVE_CORE: core, REPET_TEST_PG_BIN: pg } = process.env;
assert.ok(root && core && pg);
assert.equal(process.cwd(), root);
if (process.env.REPET_TEST_PG_TCP === "1") {
  assert.equal(process.env.PGHOST, "127.0.0.1");
  assert.equal(process.env.PGPASSFILE, join(root, "pgpass"));
  assert.match(process.env.PGPORT, /^[1-9]\d{0,4}$/);
  assert.ok(Number(process.env.PGPORT) <= 65535);
} else {
  assert.equal(process.env.PGHOST, join(root, "socket"));
}
const args = process.argv.slice(2);
assert.deepEqual(args.splice(0, 5), ["compose", "--env-file", ".env.native-test", "-f", "compose.native-test.yml"]);
const services = join(root, "services");
const privateDir = join(root, "private");
const read = () => readFileSync(services, "utf8");
function call(file, argv, options) {
  const result = spawnSync(file, argv, { stdio: "inherit", ...options });
  if (result.error) throw result.error;
  process.exitCode = result.status ?? 1;
}
switch (args.shift()) {
  case "config":
    assert.deepEqual(args, ["--quiet"]);
    break;
  case "ps":
    assert.deepEqual(args, ["--status", "running", "--services"]);
    process.stdout.write(read());
    break;
  case "stop":
    assert.deepEqual(args, ["proxy", "web", "api"]);
    writeFileSync(services, "");
    break;
  case "start": {
    const service = args.pop();
    assert.deepEqual(args, ["--wait", "--wait-timeout", "240"]);
    assert.ok(["api", "web", "proxy"].includes(service));
    if (process.env.REPET_NATIVE_FAIL_START === service && !existsSync(join(root, "start-failed"))) {
      const promoted = spawnSync(join(pg, "psql"), ["-X", "-w", "-qAt", "-d", "repet", "-c",
        "select source_key from pdf_imports where source_label='synthetic'"], { encoding: "utf8" });
      assert.equal(promoted.status, 0, promoted.stderr);
      const key = promoted.stdout.trim();
      assert.match(key, /^[a-f0-9]{64}$/);
      assert.equal(readFileSync(join(privateDir, "objects", key), "utf8"), "snapshot\n");
      writeFileSync(join(root, "start-failed"), service);
      process.exitCode = 42;
      break;
    }
    const health = spawnSync(join(pg, "psql"), ["-X", "-w", "-qAt", "-d", "repet", "-c", "select value from rehearsal_canary"], { encoding: "utf8" });
    assert.equal(health.status, 0, health.stderr);
    const running = new Set(read().trim().split("\n").filter(Boolean));
    running.add(service);
    writeFileSync(services, [...running].map(name => name + "\n").join(""));
    break;
  }
  case "run": {
    assert.deepEqual(args.splice(0, 3), ["--rm", "--no-deps", "-T"]);
    const env = { ...process.env };
    if (args[0] === "-e") {
      assert.deepEqual(args.splice(0, 2), ["-e", "PGOPTIONS=-c lock_timeout=5s -c statement_timeout=30s"]);
      env.PGOPTIONS = "-c lock_timeout=5s -c statement_timeout=30s";
    }
    const service = args.shift();
    if (service === "db-backup-client" || service === "db-restore-client") {
      const tool = args.shift();
      assert.ok((service === "db-backup-client" ? ["pg_dump"] : ["psql", "createdb", "pg_restore"]).includes(tool));
      env.PGUSER = service === "db-backup-client" ? "repet_backup" : "repet_restore";
      const pgArgs = process.env.REPET_NATIVE_CONTAINER ? args : args.map(arg => arg === "/opt/repet/postgres/grants.sql"
        ? join(core, "../../deploy/postgres/grants.sql") : arg);
      call(join(pg, tool), pgArgs, { env });
      break;
    }
    if (service === "db-maintenance") {
      assert.ok(process.env.REPET_NATIVE_MAINTENANCE_DSN);
      env.DATABASE_URL = process.env.REPET_NATIVE_MAINTENANCE_DSN;
      call(join(root, "bin/backup-tool"), args.map(arg => arg.startsWith("/private/") ? join(root, arg.slice(1)) : arg), { cwd: core, env });
      if (process.exitCode === 0 && args[0] === "restore-deletions" && env.REPET_NATIVE_LEGACY_AUDIT_REHEARSAL === "1") {
        assert.equal(read(), "");
        const database = args[args.indexOf("--database") + 1];
        assert.match(database, /^repet_restore_[\w-]+$/);
        const pgArgs = ["-XwqAt", "-v", "ON_ERROR_STOP=1", "-d", database,
          "-v", "organization=00000000-0000-4000-8000-000000000001"];
        const rehearsal = readFileSync(join(core, "../../scripts/privacy/invitation-audit-rehearsal.sql"), "utf8");
        for (const [expected, result] of [[2, "1|0|f"], [1, "1|1|t"], [0, "0|0|t"]]) {
          const cleaned = spawnSync(join(pg, "psql"), [...pgArgs, "-v", `expected_batch=${expected}`],
            { env: { ...env, PGUSER: "repet_migrate" }, input: rehearsal, encoding: "utf8" });
          assert.equal(cleaned.status, 0, cleaned.stderr);
          assert.equal(cleaned.stdout.trim(), result);
        }
      }
      break;
    }
    assert.equal(service, "--entrypoint");
    const tool = args.shift();
    assert.equal(args.shift(), "api");
    if (tool === "tar") {
      assert.deepEqual(args, ["-C", "/private", "-czf", "-", "objects"]);
      // BSD tar pads compressed stdout to a block boundary; a regular output file does not.
      const archive = join(root, "native-objects.tar.gz");
      try {
        call("tar", ["--format=ustar", "-C", privateDir, "-czf", archive, "objects"], { env: { ...process.env, COPYFILE_DISABLE: "1" } });
        if (process.exitCode === 0) call("cat", [archive]);
      } finally {
        rmSync(archive, { force: true });
      }
    } else if (tool === "/app/backup-tool") {
      call(join(root, "bin/backup-tool"), args.map(arg => arg.startsWith("/private/") ? join(root, arg.slice(1)) : arg), { cwd: core });
    } else if (tool === "sh") {
      assert.equal(args.shift(), "-ec");
      const program = args.shift().replaceAll("/private/objects", '"$REPET_NATIVE_PRIVATE"/objects');
      assert.equal(args.shift(), "sh");
      assert.equal(args.length, 2);
      assert.match(args[0], /^\/private\/\.before-[\w-]+$/);
      assert.match(args[1], /^\/private\/\.restore-[\w-]+$/);
      call("/bin/sh", ["-ec", program, "sh", ...args.map(arg => join(root, arg.slice(1)))], {
        env: { ...process.env, REPET_NATIVE_PRIVATE: privateDir }
      });
    } else throw new Error("Unsupported Compose rehearsal command");
    break;
  }
  default: throw new Error("Unknown Compose rehearsal action");
}
