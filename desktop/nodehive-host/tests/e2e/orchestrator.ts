// Boots a REAL NodeHive orchestrator for the Electron E2E suite: a postgres:16
// container + the nodehive-api monolith built from this repo. No mocks — the app
// under test talks to the same control-plane binary that runs in production.
//
// If NODEHIVE_CP_URL already points at a reachable /healthz, we reuse it (and
// require NODEHIVE_MAIL_FILE so the suite can read verification links). Otherwise
// we build + launch one, and return a stop() the global teardown calls.

import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const dir = dirname(fileURLToPath(import.meta.url)); // tests/e2e
export const repoRoot = resolve(dir, "..", "..", "..", ".."); // -> D:\NodeHive
const PG = "nodehive-e2e-pg";
const DSN = "postgres://postgres:nodehive@localhost:5544/nodehive";
const CP_URL = process.env.NODEHIVE_CP_URL || "http://localhost:8099";

export interface Orchestrator {
  cpUrl: string;
  mailFile: string;
  stop(): void;
}

async function healthy(url: string): Promise<boolean> {
  try {
    const r = await fetch(url + "/healthz");
    return r.ok;
  } catch {
    return false;
  }
}

function sh(cmd: string, args: string[], opts: { cwd?: string } = {}): string {
  return execFileSync(cmd, args, { cwd: opts.cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
}

function ensurePostgres(): void {
  try {
    sh("docker", ["exec", PG, "pg_isready", "-U", "postgres"]);
    return; // already up
  } catch {
    /* not running -> (re)create */
  }
  try {
    sh("docker", ["rm", "-f", PG]);
  } catch {
    /* none */
  }
  sh("docker", [
    "run", "-d", "--name", PG, "-p", "5544:5432",
    "-e", "POSTGRES_PASSWORD=nodehive", "-e", "POSTGRES_DB=nodehive", "postgres:16",
  ]);
  for (let i = 0; i < 30; i++) {
    try {
      sh("docker", ["exec", PG, "pg_isready", "-U", "postgres"]);
      return;
    } catch {
      execFileSync(process.execPath, ["-e", "setTimeout(()=>{},1000)"]); // ~1s
    }
  }
  throw new Error("postgres did not become ready");
}

export async function boot(): Promise<Orchestrator> {
  // Reuse an externally-managed control plane if one is already provided + up.
  if (process.env.NODEHIVE_MAIL_FILE && (await healthy(CP_URL))) {
    return { cpUrl: CP_URL, mailFile: process.env.NODEHIVE_MAIL_FILE, stop: () => {} };
  }

  ensurePostgres();

  // Fresh schema each run so persisted rows (e.g. a host named after this
  // machine) don't collide between runs; nodehive-api re-migrates on boot.
  sh("docker", ["exec", PG, "psql", "-U", "postgres", "-d", "nodehive", "-c", "DROP SCHEMA public CASCADE; CREATE SCHEMA public;"]);

  // Always rebuild the control plane + the Go engine binaries the app spawns
  // (compat check + agent). Go's build cache makes this a near no-op when
  // nothing changed, and it guarantees the suite never runs stale binaries.
  const apiExe = join(repoRoot, "bin", "nodehive-api.exe");
  process.stdout.write("[orchestrator] building nodehive-api + engine…\n");
  sh("go", ["build", "-o", apiExe, "./controlplane/cmd/nodehive-api"], { cwd: repoRoot });
  sh("go", ["build", "-o", join(repoRoot, "bin", "nodehived.exe"), "./agent/cmd/nodehived"], { cwd: repoRoot });
  sh("go", ["build", "-o", join(repoRoot, "bin", "nodehive-hostcheck.exe"), "./agent/cmd/nodehive-hostcheck"], { cwd: repoRoot });

  const mailFile = join(tmpdir(), "nodehive-e2e-mail.log");
  rmSync(mailFile, { force: true });

  const api: ChildProcess = spawn(apiExe, [], {
    cwd: repoRoot,
    windowsHide: true,
    stdio: "ignore",
    env: {
      ...process.env,
      DATABASE_URL: DSN,
      NH_ADDR: ":8099",
      NH_BASE_URL: CP_URL,
      NH_MIGRATIONS_DIR: "migrations",
      NH_MAIL_FILE: mailFile,
      // Many auth flows from one IP (localhost) in a short window — lift the
      // 10/min/IP production cap for the test control plane only.
      NH_AUTH_RATE_PER_MIN: "100000",
    },
  });

  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    if (await healthy(CP_URL)) {
      return {
        cpUrl: CP_URL,
        mailFile,
        stop: () => {
          try {
            api.kill();
          } catch {
            /* already gone */
          }
        },
      };
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  api.kill();
  throw new Error(`nodehive-api did not become healthy at ${CP_URL}`);
}
