// Turnkey k6 runner: boots a REAL nodehive-api (postgres + the built binary,
// auth rate limit lifted), mints a real nh_live_ key + host via the actual
// device-auth flow, runs tests/load/api-load.js against it, then tears down.
//
//   node tests/load/run.mjs            (from desktop/nodehive-host)

import { execFileSync, spawn } from "node:child_process";
import { readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(here, "..", "..", "..", ".."); // -> D:\NodeHive
const PG = "nodehive-e2e-pg";
const DSN = "postgres://postgres:nodehive@localhost:5544/nodehive";
const CP = "http://localhost:8099";
const MAIL = join(tmpdir(), "nodehive-load-mail.log");

const sh = (cmd, args, opts = {}) =>
  execFileSync(cmd, args, { cwd: opts.cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function healthy() {
  try {
    return (await fetch(`${CP}/healthz`)).ok;
  } catch {
    return false;
  }
}

function ensurePg() {
  try {
    sh("docker", ["exec", PG, "pg_isready", "-U", "postgres"]);
  } catch {
    try {
      sh("docker", ["rm", "-f", PG]);
    } catch {}
    sh("docker", ["run", "-d", "--name", PG, "-p", "5544:5432", "-e", "POSTGRES_PASSWORD=nodehive", "-e", "POSTGRES_DB=nodehive", "postgres:16"]);
  }
}

async function j(res) {
  try {
    return await res.json();
  } catch {
    return null;
  }
}

// Full device-auth seed -> a real minted API key + host id.
async function seed() {
  const email = `load_${Date.now()}@test.local`;
  const password = "a-very-long-password";
  if ((await fetch(`${CP}/v1/auth/signup`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email, password }) })).status !== 201)
    throw new Error("seed signup failed");

  let token = null;
  for (let i = 0; i < 20 && !token; i++) {
    await sleep(150);
    try {
      const m = [...readFileSync(MAIL, "utf8").matchAll(/token=([A-Za-z0-9._-]+)/g)];
      token = m.length ? m[m.length - 1][1] : null;
    } catch {}
  }
  if (!token) throw new Error("seed: no verification token");
  await fetch(`${CP}/v1/auth/verify-email?token=${token}`);

  const login = await fetch(`${CP}/v1/auth/login`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email, password }) });
  const cookie = (login.headers.getSetCookie?.() ?? []).map((c) => c.split(";")[0]).find((c) => c.startsWith("nh_session="));
  if (!cookie) throw new Error("seed: no session cookie");

  const ds = await j(await fetch(`${CP}/v1/auth/device/start`, { method: "POST" }));
  await fetch(`${CP}/v1/auth/device/approve`, { method: "POST", headers: { "Content-Type": "application/json", Cookie: cookie }, body: JSON.stringify({ user_code: ds.user_code }) });
  const tok = await j(await fetch(`${CP}/v1/auth/device/token`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_code: ds.device_code }) }));
  const apiKey = tok.token;

  const host = await j(await fetch(`${CP}/v1/hosts`, { method: "POST", headers: { "Content-Type": "application/json", Cookie: cookie }, body: JSON.stringify({ name: `load-rig-${Date.now().toString().slice(-6)}`, gpu_model: "RTX 4090" }) }));
  return { apiKey, hostId: host.host_id };
}

async function main() {
  ensurePg();
  sh("docker", ["exec", PG, "psql", "-U", "postgres", "-d", "nodehive", "-c", "DROP SCHEMA public CASCADE; CREATE SCHEMA public;"]);

  const apiExe = join(repoRoot, "bin", "nodehive-api.exe");
  process.stdout.write("[load] building nodehive-api…\n");
  sh("go", ["build", "-o", apiExe, "./controlplane/cmd/nodehive-api"], { cwd: repoRoot });

  rmSync(MAIL, { force: true });
  const api = spawn(apiExe, [], {
    cwd: repoRoot,
    windowsHide: true,
    stdio: "ignore",
    env: { ...process.env, DATABASE_URL: DSN, NH_ADDR: ":8099", NH_BASE_URL: CP, NH_MIGRATIONS_DIR: "migrations", NH_MAIL_FILE: MAIL, NH_AUTH_RATE_PER_MIN: "1000000" },
  });

  try {
    const deadline = Date.now() + 30_000;
    while (Date.now() < deadline && !(await healthy())) await sleep(500);
    if (!(await healthy())) throw new Error("nodehive-api did not become healthy");

    process.stdout.write("[load] seeding a real API key + host…\n");
    const { apiKey, hostId } = await seed();

    process.stdout.write(`[load] running k6 (authed refresh + onboarding) against ${CP}\n`);
    const code = await new Promise((res) => {
      const k6 = spawn("k6", ["run", join(here, "api-load.js")], {
        stdio: "inherit",
        shell: true,
        env: { ...process.env, NODEHIVE_CP_URL: CP, NODEHIVE_API_KEY: apiKey, NODEHIVE_HOST_ID: hostId },
      });
      k6.on("exit", res);
    });
    process.exitCode = code ?? 0;
  } finally {
    api.kill();
  }
}

main().catch((e) => {
  console.error(e);
  process.exit(1);
});
