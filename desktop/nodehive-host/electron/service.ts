// Production hosting lifecycle: the agent runs as a LocalSystem Windows service
// (required for Hyper-V/DDA), NOT as a console child of the user. This controller
// drives that service — query state unelevated via `sc query`, and install/start/
// stop it through a single elevated `nodehived service ...` call.
//
// It mirrors AgentSupervisor's event surface (`started` / `stopped` / `log`) so
// the hosting state machine in main.ts treats console (dev) and service (prod)
// engines identically.

import { execFile } from "node:child_process";
import { EventEmitter } from "node:events";
import { enginePath } from "./agent.js";
import { runElevated } from "./elevate.js";

const SVC = "nodehived";
const AGENT = enginePath("nodehived.exe");

export type ServiceState = "running" | "stopped" | "not-installed" | "unknown";

/** Query service state without elevation via the built-in `sc query`. */
function queryState(): Promise<ServiceState> {
  return new Promise((resolve) => {
    execFile("sc", ["query", SVC], { windowsHide: true }, (err, stdout) => {
      const out = (stdout || "") + (err?.message || "");
      if (/1060|does not exist/i.test(out)) return resolve("not-installed");
      if (/STATE\s*:\s*\d+\s+RUNNING/i.test(out)) return resolve("running");
      if (/STATE\s*:\s*\d+\s+(STOPPED|PAUSED)/i.test(out)) return resolve("stopped");
      resolve(err ? "unknown" : "stopped");
    });
  });
}

export class ServiceController extends EventEmitter {
  private last: ServiceState = "unknown";
  private timer: NodeJS.Timeout | null = null;

  get running(): boolean {
    return this.last === "running";
  }

  /** Begin watching service state and emitting started/stopped transitions. */
  watch(): void {
    if (this.timer) return;
    void this.poll();
    this.timer = setInterval(() => void this.poll(), 15_000);
    this.timer.unref?.();
  }

  stopWatching(): void {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  private async poll(): Promise<void> {
    const state = await queryState();
    if (state === this.last) return;
    const prev = this.last;
    this.last = state;
    if (state === "running") this.emit("started");
    else if (prev === "running") this.emit("stopped");
  }

  /** Install (if needed) + start the service — one UAC prompt. */
  async start(): Promise<void> {
    const res = await runElevated(AGENT, ["service", "provision"]);
    if (!res.ok) {
      this.emit("log", res.canceled ? "elevation declined — hosting not started" : "service provision failed");
      this.emit("stopped");
      return;
    }
    // Give the service a few seconds to reach RUNNING, then reflect it.
    for (let i = 0; i < 6; i++) {
      await new Promise((r) => setTimeout(r, 1500));
      if ((await queryState()) === "running") {
        this.last = "running";
        this.emit("started");
        return;
      }
    }
    this.emit("log", "service installed but not yet running — check Event Viewer / nodehived.log");
  }

  /** Stop the service (releases the GPU). One UAC prompt. */
  async stop(): Promise<void> {
    const res = await runElevated(AGENT, ["service", "stop"]);
    this.last = "stopped";
    if (!res.ok && !res.canceled) this.emit("log", "service stop failed");
    this.emit("stopped");
  }
}
