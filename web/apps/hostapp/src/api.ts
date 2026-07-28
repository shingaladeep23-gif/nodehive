// Data contract + token wiring for the nodehive-hostapp Go server.
//
// The Go shell (agent/cmd/nodehive-hostapp/main.go) serves index.html with a
// per-session token substituted into the `<meta name="nh-token">` tag. Every
// /api/* request must carry that token as the `X-NH-Token` header (loopback Host
// allowlist + constant-time token compare defeat DNS rebinding / cross-origin).
// /api/quit also accepts the token via `?t=` because sendBeacon cannot set
// headers.

// ---- View: mirrors hostreport.View (agent/internal/hostreport/hostreport.go) ----

export interface HostView {
  edition: string;
  hyperv_capable: boolean;
  hyperv_enabled: boolean;
  virtualization_enabled: boolean;
  iommu_known: boolean;
  iommu_active: boolean;
}

export interface GPUView {
  vendor: string;
  model: string;
  brand?: string;
  vram_mb: number;
  driver_version?: string;
  cuda_version?: string;
  integrated: boolean;
  dda_assignable: boolean;
  kind: string; // "discrete" | "integrated"
}

export interface BlockView {
  code: string;
  fix: string;
  fix_label: string;
  detail: string;
  steps: string[];
}

export type Verdict = "READY" | "NEEDS_SETUP" | "REJECT";

export interface View {
  verdict: Verdict;
  verdict_label: string;
  collect_error?: string;
  host: HostView;
  // Go omits empty slices as null; tolerate both.
  adapters: GPUView[] | null;
  blockers: BlockView[] | null;
  notes: string[] | null;
}

const TOKEN =
  document.querySelector<HTMLMetaElement>('meta[name="nh-token"]')?.content ??
  "";

// GET /api/check -> View. The Go server also accepts POST; GET is simplest.
export async function apiCheck(signal?: AbortSignal): Promise<View> {
  const res = await fetch("/api/check", {
    headers: { "X-NH-Token": TOKEN },
    signal,
  });
  if (!res.ok) throw new Error(`compatibility check failed (${res.status})`);
  return (await res.json()) as View;
}

// Heartbeat: keeps the Go process alive while this window is open (threshold 90s).
export function apiPing(): void {
  void fetch("/api/ping", { headers: { "X-NH-Token": TOKEN } }).catch(() => {});
}

// Ask the server to shut down. Header path for the explicit Quit button.
export function apiQuit(): void {
  void fetch(`/api/quit?t=${encodeURIComponent(TOKEN)}`, {
    method: "POST",
    headers: { "X-NH-Token": TOKEN },
  }).catch(() => {});
}

// sendBeacon on window close: cannot set headers, so the token rides on `?t=`.
export function apiQuitBeacon(): void {
  navigator.sendBeacon(`/api/quit?t=${encodeURIComponent(TOKEN)}`);
}
