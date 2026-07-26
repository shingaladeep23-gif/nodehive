// Shared, framework-free IPC contract between the Electron main process and the
// renderer. Kept in one place so the preload bridge and the React app never
// drift out of sync.

/** Why hosting is paused, when it is. */
export type PauseReason =
  | "user" // the host clicked Pause
  | "thermal" // thermal guard tripped — machine too hot
  | "battery" // laptop on battery (or unplugged)
  | "schedule" // outside the host's chosen hours
  | "in-use"; // "only when idle" and the host is actively using the PC

export type HostingState = "stopped" | "starting" | "running" | "pausing" | "paused" | "error";

export interface ThermalSample {
  /** Highest GPU core temperature seen this tick, °C (null if unreadable). */
  gpuC: number | null;
  /** Package/CPU temperature, °C (null if unreadable). */
  cpuC: number | null;
  /** True while temps are above the resume threshold (i.e. guard is holding). */
  hot: boolean;
  at: number; // epoch ms
}

export interface ThermalSettings {
  /** Pause hosting at/above this GPU temperature, °C. */
  pauseAtC: number;
  /** Resume only once GPU falls back to/below this, °C (hysteresis). */
  resumeAtC: number;
  /** Auto-resume when cool, or wait for the host to click Resume. */
  autoResume: boolean;
}

/** Earnings as the control plane actually reports them: per-week, host's share. */
export interface Earnings {
  thisWeekUsd: number;
  totalUsd: number;
  gpuHoursThisWeek: number;
  sharePct: number; // e.g. 65
}

export interface Account {
  signedIn: boolean;
  hostId: string | null;
  hostName: string | null;
  /** Control-plane view of the host: reachable/serving, or null when unknown. */
  online: boolean | null;
}

export interface HostStatus {
  state: HostingState;
  pauseReason: PauseReason | null;
  thermal: ThermalSample | null;
  settings: ThermalSettings;
  earnings: Earnings;
  account: Account;
  /** Whether the machine passed the compatibility check. */
  ready: boolean;
  agentVersion: string | null;
  appVersion: string;
}

/** Returned by startLogin — the user_code the host approves on nodehive.io. */
export interface LoginChallenge {
  userCode: string;
  verificationUri: string;
  expiresIn: number;
}

export interface EnrollResult {
  ok: boolean;
  hostId?: string;
  /** Host-friendly failure reason when ok is false. */
  error?: string;
}

// ---- channel names -------------------------------------------------------

export const IPC = {
  // renderer -> main (invoke)
  getStatus: "host:getStatus",
  startHosting: "host:start",
  pauseHosting: "host:pause",
  resumeHosting: "host:resume",
  runCompatCheck: "host:compatCheck",
  setThermal: "host:setThermal",
  enrollMachine: "host:enroll",
  startLogin: "account:startLogin",
  logout: "account:logout",
  openExternal: "app:openExternal",
  quit: "app:quit",
  // main -> renderer (send)
  statusChanged: "host:statusChanged",
  log: "host:log",
} as const;

/** The API surface the preload bridge exposes on window.nodehive. */
export interface HostBridge {
  getStatus(): Promise<HostStatus>;
  start(): Promise<HostStatus>;
  pause(): Promise<HostStatus>;
  resume(): Promise<HostStatus>;
  runCompatCheck(): Promise<CompatResult>;
  setThermal(next: Partial<ThermalSettings>): Promise<HostStatus>;
  enroll(): Promise<EnrollResult>;
  startLogin(): Promise<LoginChallenge>;
  logout(): Promise<HostStatus>;
  openExternal(url: string): Promise<void>;
  quit(): Promise<void>;
  onStatus(cb: (s: HostStatus) => void): () => void;
}

export interface CompatResult {
  verdict: "READY" | "NEEDS_SETUP" | "REJECT";
  verdictLabel: string;
  blockers: { label: string; detail: string; steps: string[] }[];
  gpu: { model: string; vramMb: number; assignable: boolean } | null;
  raw?: unknown;
}
