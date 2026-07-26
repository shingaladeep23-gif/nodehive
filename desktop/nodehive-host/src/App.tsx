import { useCallback, useEffect, useState } from "react";
import {
  Activity,
  CheckCircle2,
  Cpu,
  ExternalLink,
  Loader2,
  LogIn,
  LogOut,
  Pause,
  Play,
  Power,
  ServerCog,
  ShieldCheck,
  Thermometer,
  TriangleAlert,
  Wrench,
} from "lucide-react";
import type { CompatResult, HostStatus, LoginChallenge } from "../shared/ipc.js";

const nh = window.nodehive;

// ---- small presentational helpers ----------------------------------------

function Gauge({ value, max, warnAt }: { value: number | null; max: number; warnAt: number }) {
  const pct = value == null ? 0 : Math.min(100, Math.round((value / max) * 100));
  const hot = value != null && value >= warnAt;
  return (
    <div className="h-2.5 w-full overflow-hidden rounded-full bg-panel-2">
      <div
        className={`h-full rounded-full transition-all duration-500 ${hot ? "bg-danger" : "nh-gradient-bg"}`}
        style={{ width: `${pct}%` }}
      />
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl border border-line bg-panel/60 p-4">
      <div className="text-2xl font-semibold tracking-tight">{value}</div>
      <div className="mt-1 text-xs text-faint">{label}</div>
    </div>
  );
}

// ---- state chrome ---------------------------------------------------------

const STATE_UI: Record<HostStatus["state"], { label: string; tone: string; dot: string }> = {
  stopped: { label: "Not hosting", tone: "text-faint", dot: "bg-faint" },
  starting: { label: "Starting…", tone: "text-warn", dot: "bg-warn animate-pulse" },
  running: { label: "Hosting — active", tone: "text-ok", dot: "bg-ok" },
  pausing: { label: "Pausing…", tone: "text-warn", dot: "bg-warn animate-pulse" },
  paused: { label: "Paused", tone: "text-warn", dot: "bg-warn" },
  error: { label: "Error", tone: "text-danger", dot: "bg-danger" },
};

const PAUSE_COPY: Record<string, string> = {
  thermal: "Your machine got hot — hosting paused to let it cool.",
  user: "You paused hosting.",
  battery: "On battery — hosting paused to protect your charge.",
  schedule: "Outside your hosting hours.",
  "in-use": "You're using the PC — hosting waits until it's idle.",
};

/** Sign-in state + device-login challenge, or the signed-in host summary. */
function AccountBar({ status }: { status: HostStatus }) {
  const [challenge, setChallenge] = useState<LoginChallenge | null>(null);
  const [busy, setBusy] = useState(false);
  const [enrolling, setEnrolling] = useState(false);
  const [enrollErr, setEnrollErr] = useState("");

  async function enroll() {
    setEnrolling(true);
    setEnrollErr("");
    try {
      const res = await nh.enroll();
      if (!res.ok) setEnrollErr(res.error ?? "Enrollment failed.");
    } finally {
      setEnrolling(false);
    }
  }

  // Once the background poll signs us in, clear the challenge card.
  useEffect(() => {
    if (status.account.signedIn) setChallenge(null);
  }, [status.account.signedIn]);

  async function signIn() {
    setBusy(true);
    try {
      const c = await nh.startLogin();
      setChallenge(c);
      void nh.openExternal(c.verificationUri);
    } finally {
      setBusy(false);
    }
  }

  if (status.account.signedIn) {
    const a = status.account;
    // Signed in but this machine isn't a host yet -> offer one-click enrollment.
    if (!a.hostId) {
      return (
        <div className="rounded-xl border border-accent/40 bg-accent/5 p-4">
          <div className="flex items-center justify-between gap-4">
            <div className="text-sm">
              <div className="font-medium text-fg">Enroll this machine to start earning</div>
              <p className="mt-0.5 text-[13px] text-muted">
                Registers this PC as your host and connects it to NodeHive. You can pause or remove it
                anytime.
              </p>
            </div>
            <div className="flex shrink-0 items-center gap-3">
              <button type="button" className="text-xs text-faint hover:text-fg" onClick={() => void nh.logout()}>
                Sign out
              </button>
              <button
                type="button"
                onClick={() => void enroll()}
                disabled={enrolling}
                className="inline-flex items-center gap-1.5 rounded-lg nh-gradient-bg px-4 py-2 text-sm font-medium text-white disabled:opacity-60"
              >
                {enrolling ? <Loader2 className="size-4 animate-spin" /> : <ServerCog className="size-4" />}
                {enrolling ? "Enrolling…" : "Enroll this machine"}
              </button>
            </div>
          </div>
          {enrollErr && <p className="mt-3 text-[13px] text-danger">{enrollErr}</p>}
        </div>
      );
    }
    return (
      <div className="flex items-center justify-between rounded-xl border border-line bg-panel/60 px-4 py-3 text-sm">
        <div className="flex items-center gap-2.5">
          <span
            className={`size-2 rounded-full ${a.online ? "bg-ok" : a.online === false ? "bg-warn" : "bg-faint"}`}
          />
          <span className="text-muted">
            Signed in · <span className="text-fg">{a.hostName}</span>{" "}
            {a.online ? "· reachable" : a.online === false ? "· offline" : ""}
          </span>
        </div>
        <button type="button" className="inline-flex items-center gap-1.5 text-faint hover:text-fg" onClick={() => void nh.logout()}>
          <LogOut className="size-3.5" /> Sign out
        </button>
      </div>
    );
  }

  if (challenge) {
    return (
      <div className="rounded-xl border border-accent/40 bg-accent/5 p-4 text-sm">
        <p className="text-muted">
          Approve this code at{" "}
          <button type="button" className="text-accent underline" onClick={() => void nh.openExternal(challenge.verificationUri)}>
            {challenge.verificationUri.replace(/^https?:\/\//, "")} <ExternalLink className="inline size-3" />
          </button>
        </p>
        <div data-testid="device-user-code" className="mt-2 font-mono text-2xl font-semibold tracking-[0.3em] text-fg">{challenge.userCode}</div>
        <p className="mt-2 flex items-center gap-2 text-xs text-faint">
          <Loader2 className="size-3.5 animate-spin" /> Waiting for approval…
        </p>
      </div>
    );
  }

  return (
    <div className="flex items-center justify-between rounded-xl border border-line bg-panel/60 px-4 py-3 text-sm">
      <span className="text-muted">Sign in to see your real earnings and payouts.</span>
      <button
        type="button"
        onClick={() => void signIn()}
        disabled={busy}
        className="inline-flex items-center gap-1.5 rounded-lg nh-gradient-bg px-3 py-1.5 text-xs font-medium text-white disabled:opacity-60"
      >
        {busy ? <Loader2 className="size-3.5 animate-spin" /> : <LogIn className="size-3.5" />} Sign in
      </button>
    </div>
  );
}

export function App() {
  const [status, setStatus] = useState<HostStatus | null>(null);
  const [compat, setCompat] = useState<CompatResult | null>(null);
  const [checking, setChecking] = useState(false);

  useEffect(() => {
    void nh.getStatus().then(setStatus);
    return nh.onStatus(setStatus);
  }, []);

  const runCheck = useCallback(async () => {
    setChecking(true);
    try {
      setCompat(await nh.runCompatCheck());
    } finally {
      setChecking(false);
    }
  }, []);

  if (!status) {
    return (
      <div className="grid h-full place-items-center text-muted">
        <Loader2 className="size-6 animate-spin" />
      </div>
    );
  }

  const s = STATE_UI[status.state];
  const t = status.thermal;

  return (
    <div className="relative flex h-full flex-col overflow-hidden">
      {/* header */}
      <header className="relative isolate border-b border-line/60 px-8 py-5">
        <div className="nh-aura pointer-events-none absolute inset-0 -z-10" aria-hidden />
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <svg viewBox="0 0 32 32" className="size-6" aria-hidden>
              <defs>
                <linearGradient id="lg" x1="4" y1="2" x2="28" y2="30" gradientUnits="userSpaceOnUse">
                  <stop stopColor="#4f8cff" />
                  <stop offset=".55" stopColor="#7b5cff" />
                  <stop offset="1" stopColor="#29d3e6" />
                </linearGradient>
              </defs>
              <polygon points="16,2 28,9 28,23 16,30 4,23 4,9" fill="url(#lg)" />
              <polygon points="16,8 22,11.5 22,20.5 16,24 10,20.5 10,11.5" fill="#0a0a0f" opacity="0.85" />
            </svg>
            <span className="font-mono text-sm font-semibold">
              Node<span className="nh-gradient-text">Hive</span> Host
            </span>
          </div>
          <div className="flex items-center gap-2 text-sm">
            <span className={`size-2 rounded-full ${s.dot}`} />
            <span className={s.tone}>{s.label}</span>
          </div>
        </div>
      </header>

      <main className="flex-1 overflow-y-auto px-8 py-7">
        {/* ONBOARDING — machine not yet confirmed ready */}
        {!status.ready ? (
          <section className="mx-auto max-w-2xl">
            <div className="mb-2 font-mono text-[11px] uppercase tracking-[0.2em] text-accent">
              Step 1 · Compatibility
            </div>
            <h1 className="text-3xl font-semibold tracking-tight">
              Can this PC <span className="nh-gradient-text">host?</span>
            </h1>
            <p className="mt-3 text-[15px] leading-relaxed text-muted">
              We run a quick, read-only check of your GPU and virtualization support. Nothing is
              installed and nothing on your machine is changed.
            </p>

            <button
              type="button"
              onClick={() => void runCheck()}
              disabled={checking}
              className="mt-6 inline-flex items-center gap-2 rounded-xl nh-gradient-bg px-5 py-2.5 text-sm font-medium text-white disabled:opacity-60"
            >
              {checking ? <Loader2 className="size-4 animate-spin" /> : <Cpu className="size-4" />}
              {checking ? "Checking your PC…" : "Run compatibility check"}
            </button>

            {compat && (
              <div className="mt-8 space-y-4">
                <div
                  className={`flex items-start gap-4 rounded-2xl border p-5 ${
                    compat.verdict === "READY"
                      ? "border-ok/40 bg-ok/10"
                      : compat.verdict === "NEEDS_SETUP"
                        ? "border-warn/40 bg-warn/10"
                        : "border-danger/40 bg-danger/10"
                  }`}
                >
                  {compat.verdict === "READY" ? (
                    <CheckCircle2 className="mt-0.5 size-6 shrink-0 text-ok" />
                  ) : compat.verdict === "NEEDS_SETUP" ? (
                    <Wrench className="mt-0.5 size-6 shrink-0 text-warn" />
                  ) : (
                    <TriangleAlert className="mt-0.5 size-6 shrink-0 text-danger" />
                  )}
                  <div>
                    <div className="font-semibold">
                      {compat.verdict === "READY"
                        ? "Your PC can host"
                        : compat.verdict === "NEEDS_SETUP"
                          ? "A little setup needed"
                          : "This PC can't host yet"}
                    </div>
                    <p className="mt-1 text-sm text-muted">{compat.verdictLabel}</p>
                    {compat.gpu && (
                      <p className="mt-2 font-mono text-xs text-faint">
                        {compat.gpu.model} · {(compat.gpu.vramMb / 1024).toFixed(0)} GB VRAM ·{" "}
                        {compat.gpu.assignable ? "rentable" : "not rentable alone"}
                      </p>
                    )}
                  </div>
                </div>

                {compat.blockers.map((b, i) => (
                  <div key={i} className="rounded-xl border border-line bg-panel/60 p-4">
                    <div className="text-sm font-medium">{b.detail}</div>
                    <ol className="mt-2 space-y-1.5">
                      {b.steps.map((step, j) => (
                        <li key={j} className="flex gap-2.5 text-[13px] text-muted">
                          <span className="mt-0.5 grid size-5 shrink-0 place-items-center rounded-full bg-panel-2 font-mono text-[11px] text-faint">
                            {j + 1}
                          </span>
                          {step}
                        </li>
                      ))}
                    </ol>
                  </div>
                ))}
              </div>
            )}
          </section>
        ) : (
          /* DASHBOARD — ready to host */
          <section className="mx-auto max-w-3xl space-y-6">
            {/* hosting control */}
            <div className="rounded-2xl border border-line bg-panel/60 p-6">
              <div className="flex items-center justify-between gap-6">
                <div>
                  <h2 className="text-lg font-semibold">Hosting</h2>
                  <p className="mt-1 text-sm text-muted">
                    {status.state === "running"
                      ? "Your GPU is available to renters. You're earning while it's in use."
                      : status.pauseReason
                        ? PAUSE_COPY[status.pauseReason]
                        : "Start hosting to make your idle GPU available for paid work."}
                  </p>
                </div>
                {status.state === "running" || status.state === "starting" ? (
                  <button
                    type="button"
                    onClick={() => void nh.pause()}
                    className="inline-flex items-center gap-2 rounded-xl border border-line bg-panel-2 px-5 py-2.5 text-sm font-medium hover:border-line-strong"
                  >
                    <Pause className="size-4" /> Pause
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => void (status.state === "paused" ? nh.resume() : nh.start())}
                    className="inline-flex items-center gap-2 rounded-xl nh-gradient-bg px-5 py-2.5 text-sm font-medium text-white"
                  >
                    <Play className="size-4" /> {status.state === "paused" ? "Resume" : "Start hosting"}
                  </button>
                )}
              </div>
            </div>

            {/* account + earnings */}
            <AccountBar status={status} />
            <div className="grid grid-cols-3 gap-4">
              <Stat label="This week" value={`$${status.earnings.thisWeekUsd.toFixed(2)}`} />
              <Stat label="All-time" value={`$${status.earnings.totalUsd.toFixed(2)}`} />
              <Stat
                label={`GPU-hours (wk) · you keep ${status.earnings.sharePct}%`}
                value={status.earnings.gpuHoursThisWeek.toFixed(1)}
              />
            </div>

            {/* thermal guard */}
            <div className="rounded-2xl border border-line bg-panel/60 p-6">
              <div className="mb-4 flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Thermometer className="size-4 text-accent" />
                  <h2 className="text-sm font-semibold">Thermal guard</h2>
                </div>
                <span className="text-xs text-faint">
                  auto-pauses at {status.settings.pauseAtC}°C
                </span>
              </div>

              <div className="space-y-3">
                <div className="flex items-center justify-between text-sm">
                  <span className="text-muted">
                    <Activity className="mr-1.5 inline size-3.5" /> GPU temperature
                  </span>
                  <span className={t?.hot ? "text-danger" : "text-fg"}>
                    {t?.gpuC != null ? `${t.gpuC}°C` : "—"}
                    {t?.hot ? " · cooling" : t?.gpuC != null ? " · safe" : ""}
                  </span>
                </div>
                <Gauge value={t?.gpuC ?? null} max={100} warnAt={status.settings.pauseAtC} />
                {t?.cpuC != null && (
                  <div className="flex items-center justify-between text-xs text-faint">
                    <span>CPU package</span>
                    <span>{t.cpuC}°C</span>
                  </div>
                )}
              </div>

              {/* threshold + auto-resume controls */}
              <div className="mt-5 flex flex-wrap items-center gap-6 border-t border-line/60 pt-5">
                <label className="flex flex-1 flex-col gap-1.5 text-xs text-muted">
                  <span>Pause threshold — {status.settings.pauseAtC}°C</span>
                  <input
                    type="range"
                    min={70}
                    max={90}
                    value={status.settings.pauseAtC}
                    onChange={(e) => {
                      const pauseAtC = Number(e.target.value);
                      void nh.setThermal({ pauseAtC, resumeAtC: Math.min(pauseAtC - 8, pauseAtC) });
                    }}
                    className="accent-[var(--color-accent)]"
                  />
                </label>
                <label className="flex cursor-pointer items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={status.settings.autoResume}
                    onChange={(e) => void nh.setThermal({ autoResume: e.target.checked })}
                    className="size-4 accent-[var(--color-accent)]"
                  />
                  Auto-resume when cool
                </label>
              </div>
            </div>

            {/* security reassurance */}
            <div className="flex items-start gap-3 rounded-2xl border border-line bg-panel/40 p-5 text-sm text-muted">
              <ShieldCheck className="mt-0.5 size-5 shrink-0 text-accent" />
              <p>
                Renters work inside a sealed virtual machine with the GPU and nothing else — no path
                to your files or your network. Hosting yields the moment you need the GPU back, or if
                the machine runs hot. No remote sandbox is absolute, and we say so plainly.
              </p>
            </div>
          </section>
        )}
      </main>

      {/* footer */}
      <footer className="flex items-center justify-between border-t border-line/60 px-8 py-3 text-xs text-faint">
        <span>
          v{status.appVersion}
          {status.agentVersion ? ` · engine ${status.agentVersion}` : ""}
        </span>
        <div className="flex items-center gap-4">
          <button
            type="button"
            className="hover:text-fg"
            onClick={() => void nh.openExternal("https://nodehive.io/start-hosting/")}
          >
            Help
          </button>
          <button
            type="button"
            className="inline-flex items-center gap-1.5 hover:text-fg"
            onClick={() => void nh.quit()}
          >
            <Power className="size-3.5" /> Quit
          </button>
        </div>
      </footer>
    </div>
  );
}
