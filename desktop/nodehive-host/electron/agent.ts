// Supervises the privileged Go datapath engine (WireGuard dial-out, Hyper-V DDA
// GPU passthrough, VM lifecycle). Electron owns the UI and policy; the Go agent
// does the actual virtualization. We bundle both binaries in resources/engine/.

import { execFile, spawn, type ChildProcess } from "node:child_process";
import { EventEmitter } from "node:events";
import { existsSync } from "node:fs";
import { join } from "node:path";
import { app } from "electron";
import type { CompatResult } from "../shared/ipc.js";

/** Resolve a bundled engine binary in dev (repo bin/) or packaged (resources/). */
export function enginePath(exe: string): string {
  const packaged = join(process.resourcesPath, "engine", exe);
  if (app.isPackaged && existsSync(packaged)) return packaged;
  // Dev fallback: the repo's built binaries.
  return join(app.getAppPath(), "..", "..", "bin", exe);
}

const HOSTCHECK = enginePath("nodehive-hostcheck.exe");
const AGENT = enginePath("nodehived.exe");

export class AgentSupervisor extends EventEmitter {
  private proc: ChildProcess | null = null;
  private wantRunning = false;

  get running(): boolean {
    return this.proc != null && this.proc.exitCode == null;
  }

  /** Read-only hardware verdict via the Go hostcheck engine (--json). */
  runCompatCheck(): Promise<CompatResult> {
    return new Promise((resolve) => {
      execFile(HOSTCHECK, ["--json"], { timeout: 30000, windowsHide: true }, (_err, stdout) => {
        try {
          const v = JSON.parse(stdout) as {
            verdict: CompatResult["verdict"];
            verdict_label: string;
            adapters?: { model: string; vram_mb: number; dda_assignable: boolean; integrated: boolean }[];
            blockers?: { fix_label: string; detail: string; steps: string[] }[];
          };
          const gpu = (v.adapters ?? []).find((a) => !a.integrated) ?? null;
          resolve({
            verdict: v.verdict ?? "REJECT",
            verdictLabel: v.verdict_label ?? "",
            blockers: (v.blockers ?? []).map((b) => ({
              label: b.fix_label,
              detail: b.detail,
              steps: b.steps ?? [],
            })),
            gpu: gpu ? { model: gpu.model, vramMb: gpu.vram_mb, assignable: gpu.dda_assignable } : null,
            raw: v,
          });
        } catch {
          resolve({
            verdict: "REJECT",
            verdictLabel: "Couldn't read this machine — the compatibility engine didn't respond.",
            blockers: [],
            gpu: null,
          });
        }
      });
    });
  }

  /** Detect the bundled agent version. */
  version(): Promise<string | null> {
    return new Promise((resolve) => {
      execFile(AGENT, ["--version"], { timeout: 5000, windowsHide: true }, (err, stdout) => {
        resolve(err ? null : stdout.trim() || null);
      });
    });
  }

  /** Start (or keep) the agent serving. Idempotent. */
  start(): void {
    this.wantRunning = true;
    if (this.running) return;
    // Console/foreground mode (arg-less). In production the agent also installs
    // as a LocalSystem service via `nodehived service install|start`; the app
    // supervises the foreground process here for the interactive host session.
    this.proc = spawn(AGENT, [], { windowsHide: true, stdio: ["ignore", "pipe", "pipe"] });
    this.proc.stdout?.on("data", (d: Buffer) => this.emit("log", d.toString()));
    this.proc.stderr?.on("data", (d: Buffer) => this.emit("log", d.toString()));
    this.proc.on("exit", (code) => {
      this.emit("log", `agent exited (${code})`);
      this.proc = null;
      // Crash-only restart while the host still wants to be hosting.
      if (this.wantRunning) setTimeout(() => this.start(), 2000);
      else this.emit("stopped");
    });
    this.emit("started");
  }

  /** Stop serving and release the GPU (used by pause + quit). */
  stop(): void {
    this.wantRunning = false;
    if (this.proc) {
      // Graceful first; the agent traps SIGTERM to tear the VM down cleanly.
      this.proc.kill("SIGTERM");
    }
  }
}
