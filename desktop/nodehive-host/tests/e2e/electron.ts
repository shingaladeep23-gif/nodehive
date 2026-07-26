import { _electron, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { statePath } from "./state";

const dir = dirname(fileURLToPath(import.meta.url));
const appDir = resolve(dir, "..", ".."); // desktop/nodehive-host

export function orchState(): { cpUrl: string; mailFile: string } {
  return JSON.parse(readFileSync(statePath, "utf8"));
}

export interface Launched {
  app: ElectronApplication;
  page: Page;
  userDataDir: string;
}

/**
 * Launch the actual built Electron app against the real orchestrator. Each launch
 * gets an isolated --user-data-dir (fresh store / signed-out) unless one is
 * passed in (used to assert persistence across restarts).
 */
export async function launchApp(opts: { forceReady?: boolean; userDataDir?: string } = {}): Promise<Launched> {
  const { cpUrl, mailFile } = orchState();
  const userDataDir = opts.userDataDir ?? mkdtempSync(join(tmpdir(), "nh-e2e-ud-"));
  const app = await _electron.launch({
    args: [appDir, `--user-data-dir=${userDataDir}`],
    env: {
      ...process.env,
      NODEHIVE_LOAD_DIST: "1",
      NODEHIVE_CP_URL: cpUrl,
      NODEHIVE_MAIL_FILE: mailFile,
      ...(opts.forceReady ? { NODEHIVE_E2E_READY: "1" } : {}),
    },
  });
  if (process.env.E2E_DEBUG) {
    app.process().stdout?.on("data", (d) => process.stdout.write(`[main] ${d}`));
    app.process().stderr?.on("data", (d) => process.stdout.write(`[main:err] ${d}`));
  }
  const page = await app.firstWindow();
  if (process.env.E2E_DEBUG) {
    page.on("console", (m) => process.stdout.write(`[renderer] ${m.text()}\n`));
    page.on("pageerror", (e) => process.stdout.write(`[renderer:err] ${e.message}\n`));
  }
  await page.waitForLoadState("domcontentloaded");
  return { app, page, userDataDir };
}
