// Tiny JSON-file settings store under the app's userData dir. Holds the things
// that must survive restarts: the device API key (so the host stays signed in),
// the control-plane URL, and the thermal preferences. Intentionally not
// encrypted-at-rest in v1 — the API key is a per-device, revocable customer key,
// not the password (that never enters the app; see the device-auth flow).

import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { app } from "electron";
import type { ThermalSettings } from "../shared/ipc.js";

export interface Persisted {
  apiKey: string | null;
  controlPlaneUrl: string;
  thermal: ThermalSettings;
}

const DEFAULTS: Persisted = {
  apiKey: null,
  controlPlaneUrl: process.env.NODEHIVE_CP_URL ?? "https://api.nodehive.io",
  thermal: { pauseAtC: 83, resumeAtC: 72, autoResume: true },
};

export class Store {
  private path = join(app.getPath("userData"), "settings.json");
  private data: Persisted;

  constructor() {
    let loaded: Partial<Persisted> = {};
    try {
      if (existsSync(this.path)) loaded = JSON.parse(readFileSync(this.path, "utf8"));
    } catch {
      /* corrupt/absent -> defaults */
    }
    this.data = { ...DEFAULTS, ...loaded, thermal: { ...DEFAULTS.thermal, ...loaded.thermal } };
  }

  get<K extends keyof Persisted>(key: K): Persisted[K] {
    return this.data[key];
  }

  set<K extends keyof Persisted>(key: K, value: Persisted[K]): void {
    this.data[key] = value;
    this.flush();
  }

  private flush(): void {
    try {
      writeFileSync(this.path, JSON.stringify(this.data, null, 2), { mode: 0o600 });
    } catch {
      /* best-effort */
    }
  }
}
