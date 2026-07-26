// Thermal guard: the "runs hot -> hosting stops automatically" feature.
//
// It polls the GPU temperature (authoritative, via nvidia-smi) and the CPU/
// package temperature (via systeminformation as a fallback signal) on a short
// interval, and reports a debounced hot/cool verdict with hysteresis so hosting
// doesn't flap on and off around a single threshold.

import { execFile } from "node:child_process";
import { EventEmitter } from "node:events";
import si from "systeminformation";
import type { ThermalSample, ThermalSettings } from "../shared/ipc.js";

const POLL_MS = 4000;

/** Read the hottest NVIDIA GPU core temp via nvidia-smi. null if unavailable. */
function readGpuTemp(): Promise<number | null> {
  return new Promise((resolve) => {
    execFile(
      "nvidia-smi",
      ["--query-gpu=temperature.gpu", "--format=csv,noheader,nounits"],
      { timeout: 3000, windowsHide: true },
      (err, stdout) => {
        if (err) return resolve(null);
        const temps = stdout
          .split(/\r?\n/)
          .map((l) => Number.parseInt(l.trim(), 10))
          .filter((n) => Number.isFinite(n));
        resolve(temps.length ? Math.max(...temps) : null);
      },
    );
  });
}

async function readCpuTemp(): Promise<number | null> {
  try {
    const t = await si.cpuTemperature();
    return Number.isFinite(t.main) && t.main > 0 ? t.main : null;
  } catch {
    return null;
  }
}

export interface ThermalGuardEvents {
  /** A fresh sample every tick (for the live UI gauge). */
  sample: (s: ThermalSample) => void;
  /** Crossed the pause threshold — hosting should yield now. */
  overheat: (s: ThermalSample) => void;
  /** Cooled back below the resume threshold. */
  cooled: (s: ThermalSample) => void;
}

export class ThermalGuard extends EventEmitter {
  private timer: NodeJS.Timeout | null = null;
  private hot = false;
  private settings: ThermalSettings;

  constructor(settings: ThermalSettings) {
    super();
    this.settings = settings;
  }

  get isHot(): boolean {
    return this.hot;
  }

  update(settings: ThermalSettings): void {
    this.settings = settings;
  }

  start(): void {
    if (this.timer) return;
    void this.tick();
    this.timer = setInterval(() => void this.tick(), POLL_MS);
    // Don't keep the process alive just for the poll loop.
    this.timer.unref?.();
  }

  stop(): void {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  private async tick(): Promise<void> {
    const [gpuC, cpuC] = await Promise.all([readGpuTemp(), readCpuTemp()]);
    // GPU is the load we rent out, so it's the primary signal. Fall back to CPU
    // if the GPU temp is momentarily unreadable.
    const hottest = gpuC ?? cpuC;

    let hot = this.hot;
    if (hottest != null) {
      if (!this.hot && hottest >= this.settings.pauseAtC) hot = true;
      else if (this.hot && hottest <= this.settings.resumeAtC) hot = false;
    }

    const sample: ThermalSample = { gpuC, cpuC, hot, at: Date.now() };
    this.emit("sample", sample);

    if (hot && !this.hot) {
      this.hot = true;
      this.emit("overheat", sample);
    } else if (!hot && this.hot) {
      this.hot = false;
      this.emit("cooled", sample);
    }
  }

  // Typed emit/on overrides.
  override emit<K extends keyof ThermalGuardEvents>(
    event: K,
    ...args: Parameters<ThermalGuardEvents[K]>
  ): boolean {
    return super.emit(event, ...args);
  }
  override on<K extends keyof ThermalGuardEvents>(event: K, listener: ThermalGuardEvents[K]): this {
    return super.on(event, listener as (...args: unknown[]) => void);
  }
}
