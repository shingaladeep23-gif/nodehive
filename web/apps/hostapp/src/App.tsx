import { type ReactNode, useCallback, useEffect, useState } from "react";
import {
  Check,
  ChevronDown,
  Clock,
  Coins,
  Copy,
  Cpu,
  Download,
  MonitorCog,
  Power,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  TriangleAlert,
  Wrench,
  X,
  Zap,
} from "lucide-react";
import {
  Banner,
  Button,
  Card,
  CardBody,
  CardHeader,
  HiveBackdrop,
  Logo,
  Reveal,
  Spinner,
  StatePill,
  cn,
} from "@nodehive/ui";

// ---- viewmodel (mirrors agent/cmd/nodehive-hostapp/viewmodel.go) ----

interface HostView {
  edition: string;
  hyperv_capable: boolean;
  hyperv_enabled: boolean;
  virtualization_enabled: boolean;
  iommu_known: boolean;
  iommu_active: boolean;
}

interface GPUView {
  vendor: string;
  model: string;
  brand?: string;
  vram_mb: number;
  driver_version?: string;
  cuda_version?: string;
  integrated: boolean;
  dda_assignable: boolean;
  kind: string;
}

interface BlockView {
  code: string;
  fix: string;
  fix_label: string;
  detail: string;
  steps: string[];
}

interface View {
  verdict: "READY" | "NEEDS_SETUP" | "REJECT";
  verdict_label: string;
  collect_error?: string;
  host: HostView;
  adapters: GPUView[] | null;
  blockers: BlockView[] | null;
  notes: string[] | null;
}

const token =
  document.querySelector<HTMLMetaElement>('meta[name="nh-token"]')?.content ?? "";

async function apiCheck(): Promise<View> {
  const res = await fetch("/api/check", { headers: { "X-NH-Token": token } });
  if (!res.ok) throw new Error(`check failed (${res.status})`);
  return res.json();
}

function reportText(v: View): string {
  const lines = [
    `NodeHive host compatibility report`,
    `verdict: ${v.verdict} — ${v.verdict_label}`,
    ``,
    `windows: ${v.host.edition}`,
    `hyper-v capable/enabled: ${v.host.hyperv_capable}/${v.host.hyperv_enabled}`,
    `cpu virtualization: ${v.host.virtualization_enabled}`,
    `iommu: ${v.host.iommu_known ? (v.host.iommu_active ? "active" : "inactive") : "unknown"}`,
    ``,
  ];
  for (const a of v.adapters ?? []) {
    lines.push(
      `gpu: ${a.model} (${a.kind}) vram=${a.vram_mb}MB driver=${a.driver_version ?? "?"} cuda=${a.cuda_version ?? "?"} dda=${a.dda_assignable}`,
    );
  }
  for (const b of v.blockers ?? []) {
    lines.push(``, `blocker [${b.fix_label}] ${b.detail}`);
    b.steps.forEach((s, i) => lines.push(`  ${i + 1}. ${s}`));
  }
  for (const n of v.notes ?? []) lines.push(``, `note: ${n}`);
  return lines.join("\n");
}

// ---- verdict presentation ----

const VERDICT: Record<
  View["verdict"],
  { eyebrow: string; title: string; icon: typeof Check; hex: string; card: string }
> = {
  READY: {
    eyebrow: "You're ready",
    title: "Your PC can host",
    icon: Sparkles,
    hex: "nh-gradient-bg-3 text-accent-fg",
    card: "border-ok/40 bg-ok-dim/40 shadow-glow",
  },
  NEEDS_SETUP: {
    eyebrow: "Almost there",
    title: "A little setup needed",
    icon: Wrench,
    hex: "border border-warn/50 bg-warn/15 text-warn",
    card: "border-warn/40 bg-warn-dim/30",
  },
  REJECT: {
    eyebrow: "Not this machine",
    title: "This PC can't host yet",
    icon: TriangleAlert,
    hex: "border border-danger/50 bg-danger/15 text-danger",
    card: "border-danger/40 bg-danger-dim/30",
  },
};

const HEX_CLIP = "polygon(50% 0%, 93% 25%, 93% 75%, 50% 100%, 7% 75%, 7% 25%)";

/** Hexagon-clipped icon badge — the hive motif. clipPath via style prop is CSSOM,
 *  so it stays within the hostapp's strict `style-src 'self'`. */
function HexBadge({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <span
      aria-hidden
      className={cn("grid size-14 shrink-0 place-items-center", className)}
      style={{ clipPath: HEX_CLIP }}
    >
      {children}
    </span>
  );
}

function TriPill({ known, value }: { known?: boolean; value: boolean }) {
  if (known === false) return <StatePill state="unknown" tone="neutral" />;
  return value ? <StatePill state="yes" tone="ok" /> : <StatePill state="no" tone="danger" />;
}

const EARN = [
  {
    icon: Coins,
    title: "Keep 65% of what your GPU earns",
    body: "Paid monthly to the payout account you set up in your NodeHive dashboard.",
  },
  {
    icon: Clock,
    title: "You choose when it runs",
    body: "Host all the time, or only evenings and weekends — your PC, your schedule.",
  },
  {
    icon: Zap,
    title: "Only paid hours count",
    body: "You earn while a renter is actually using the GPU. Idle and offline hours cost you nothing.",
  },
];

export function App() {
  const [view, setView] = useState<View | null>(null);
  const [error, setError] = useState("");
  const [running, setRunning] = useState(true);
  const [copied, setCopied] = useState(false);

  const run = useCallback(async () => {
    setRunning(true);
    setError("");
    try {
      setView(await apiCheck());
    } catch (e) {
      setError(e instanceof Error ? e.message : "check failed");
    } finally {
      setRunning(false);
    }
  }, []);

  useEffect(() => {
    void run();
  }, [run]);

  // Keep the Go process alive while this window exists; tell it when we close.
  useEffect(() => {
    const ping = () => void fetch("/api/ping", { headers: { "X-NH-Token": token } }).catch(() => {});
    ping();
    const t = setInterval(ping, 15000);
    const bye = () => navigator.sendBeacon(`/api/quit?t=${token}`);
    window.addEventListener("pagehide", bye);
    return () => {
      clearInterval(t);
      window.removeEventListener("pagehide", bye);
    };
  }, []);

  async function copyReport() {
    if (!view) return;
    await navigator.clipboard.writeText(reportText(view));
    setCopied(true);
    setTimeout(() => setCopied(false), 1600);
  }

  function saveReport() {
    if (!view) return;
    const blob = new Blob([reportText(view)], { type: "text/plain" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = "nodehive-host-report.txt";
    a.click();
    URL.revokeObjectURL(a.href);
  }

  function quit() {
    void fetch(`/api/quit?t=${token}`, { method: "POST" }).catch(() => {});
    window.close();
  }

  const v = view;
  const cfg = v ? VERDICT[v.verdict] : null;
  const adapters = v?.adapters ?? [];
  const blockers = v?.blockers ?? [];
  const notes = v?.notes ?? [];
  const discrete = adapters.filter((a) => !a.integrated);

  return (
    <div className="relative min-h-screen">
      <HiveBackdrop />
      <div className="mx-auto max-w-3xl px-6 py-10 sm:py-14">
        <header className="mb-10 flex items-center justify-between">
          <Logo />
          <Button variant="ghost" size="sm" onClick={quit} aria-label="Quit">
            <X className="size-4" /> Quit
          </Button>
        </header>

        <Reveal as="section" className="mb-8">
          <div className="mb-3 font-mono text-[11px] font-medium uppercase tracking-[0.2em] text-accent">
            Become a host
          </div>
          <h1 className="text-3xl font-semibold leading-tight tracking-tight sm:text-4xl">
            Turn your gaming PC into <span className="nh-gradient-text">income</span>
          </h1>
          <p className="mt-3 max-w-xl text-[15px] leading-relaxed text-muted">
            This quick check looks at your PC and tells you whether it can earn as a NodeHive host.
            Nothing is installed, and nothing on your machine is changed.
          </p>
        </Reveal>

        {running && (
          <div className="rounded-2xl border border-line bg-panel/60 backdrop-blur-sm">
            <Spinner label="Checking your PC…" className="py-24" />
          </div>
        )}

        {!running && error && (
          <Banner tone="danger">
            {error} — the checker couldn't reach this app. Close it fully and open it again, then
            re-run.
          </Banner>
        )}

        {!running && v && cfg && (
          <div className="space-y-5">
            {/* Verdict hero */}
            <Reveal className={cn("flex items-center gap-5 rounded-2xl border p-6", cfg.card)}>
              <HexBadge className={cfg.hex}>
                <cfg.icon className="size-6" />
              </HexBadge>
              <div className="min-w-0">
                <div className="font-mono text-[11px] font-medium uppercase tracking-[0.2em] text-muted">
                  {cfg.eyebrow}
                </div>
                <h2 className="mt-1 text-2xl font-semibold tracking-tight text-fg">{cfg.title}</h2>
                <p className="mt-1 text-sm leading-relaxed text-muted">{v.verdict_label}</p>
                {v.collect_error && (
                  <p className="mt-2 text-[13px] text-warn">
                    Heads up — the check ran with limited access: {v.collect_error}
                  </p>
                )}
              </div>
            </Reveal>

            {/* Guided fixes */}
            {blockers.length > 0 && (
              <Reveal delayMs={60}>
                <Card>
                  <CardHeader
                    title="How to get this PC ready"
                    subtitle="Work through these in order. Run the check again after each one — no need to do them all at once."
                  />
                  <CardBody className="space-y-4">
                    {blockers.map((b, i) => (
                      <div
                        key={b.code + i}
                        className={cn(
                          "rounded-xl border p-4",
                          b.fix === "none" ? "border-danger/40 bg-danger-dim/40" : "border-warn/40 bg-warn-dim/30",
                        )}
                      >
                        <div className="flex items-center gap-2">
                          <span
                            aria-hidden
                            className={cn(
                              "grid size-6 shrink-0 place-items-center rounded-md",
                              b.fix === "none" ? "bg-danger/15 text-danger" : "bg-warn/15 text-warn",
                            )}
                          >
                            <Wrench className="size-3.5" />
                          </span>
                          <StatePill state={b.fix_label} tone={b.fix === "none" ? "danger" : "warn"} />
                        </div>
                        <p className="mt-2.5 text-sm leading-relaxed text-fg">{b.detail}</p>
                        {b.steps.length > 0 && (
                          <ol className="mt-3 space-y-2">
                            {b.steps.map((s, j) => (
                              <li key={j} className="flex gap-3 text-[13px] leading-relaxed text-muted">
                                <span className="grid size-5 shrink-0 place-items-center rounded-full bg-panel-2 font-mono text-[11px] text-faint">
                                  {j + 1}
                                </span>
                                <span className="pt-0.5">{s}</span>
                              </li>
                            ))}
                          </ol>
                        )}
                      </div>
                    ))}
                  </CardBody>
                </Card>
              </Reveal>
            )}

            {/* Your graphics — the exciting part for a gamer */}
            {adapters.length > 0 && (
              <Reveal delayMs={100}>
                <Card>
                  <CardHeader
                    title={
                      <span className="flex items-center gap-2">
                        <Cpu className="size-4 text-accent" /> Your graphics
                      </span>
                    }
                    subtitle={
                      discrete.length > 0
                        ? "The discrete GPU below is what renters pay to use."
                        : "We didn't find a dedicated gaming GPU — that's what earns."
                    }
                  />
                  <CardBody className="space-y-3">
                    {adapters.map((a, i) => (
                      <div
                        key={i}
                        className={cn(
                          "rounded-xl border p-4",
                          a.integrated ? "border-line bg-panel-2/50" : "border-line-strong bg-panel-2",
                        )}
                      >
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-mono text-sm font-semibold text-fg">{a.model}</span>
                          <StatePill state={a.kind} tone={a.kind === "discrete" ? "accent" : "neutral"} />
                          {a.dda_assignable ? (
                            <StatePill state="rentable" tone="ok" />
                          ) : (
                            <StatePill state="not rentable alone" tone="neutral" />
                          )}
                        </div>
                        <p className="mt-2 font-mono text-[12px] text-muted">
                          {a.vram_mb > 0 && <>{(a.vram_mb / 1024).toFixed(0)} GB VRAM · </>}
                          driver {a.driver_version || "?"} · CUDA {a.cuda_version || "?"}
                          {a.brand && <> · {a.brand}</>}
                        </p>
                      </div>
                    ))}
                  </CardBody>
                </Card>
              </Reveal>
            )}

            {/* How earning works — for anyone who can get there */}
            {v.verdict !== "REJECT" && (
              <Reveal delayMs={140}>
                <Card>
                  <CardHeader
                    title={v.verdict === "READY" ? "You're in — here's how earning works" : "Why it's worth the setup"}
                  />
                  <CardBody className="space-y-4">
                    <ul className="space-y-3.5">
                      {EARN.map((e) => (
                        <li key={e.title} className="flex gap-3.5">
                          <span
                            aria-hidden
                            className="mt-0.5 grid size-8 shrink-0 place-items-center rounded-lg bg-accent/10 text-accent"
                          >
                            <e.icon className="size-4" />
                          </span>
                          <div>
                            <div className="text-sm font-medium text-fg">{e.title}</div>
                            <p className="mt-0.5 text-[13px] leading-relaxed text-muted">{e.body}</p>
                          </div>
                        </li>
                      ))}
                    </ul>

                    <div className="rounded-xl border border-line bg-panel-2/50 p-4">
                      <div className="flex items-center gap-2 text-sm font-medium text-fg">
                        <ShieldCheck className="size-4 text-accent" /> Is this safe?
                      </div>
                      <p className="mt-2 text-[13px] leading-relaxed text-muted">
                        Renters work inside an isolated virtual machine on your PC. You won't see their
                        work, and NodeHive is built so they can't reach your files — but no remote
                        security is absolute, and we say so plainly. You stay in control: pause or stop
                        hosting whenever you want.
                      </p>
                    </div>

                    {v.verdict === "READY" && (
                      <p className="text-[13px] leading-relaxed text-muted">
                        <span className="font-medium text-fg">Next step:</span> sign in to your NodeHive
                        dashboard and open <span className="font-mono text-fg">My hosts → Enroll a machine</span>{" "}
                        to get this PC earning.
                      </p>
                    )}
                  </CardBody>
                </Card>
              </Reveal>
            )}

            {/* Notes */}
            {notes.length > 0 && (
              <Reveal delayMs={160}>
                <Card>
                  <CardHeader title="Good to know" subtitle="Informational — not blockers." />
                  <CardBody>
                    <ul className="space-y-2">
                      {notes.map((n, i) => (
                        <li key={i} className="flex gap-2.5 text-[13px] leading-relaxed text-muted">
                          <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-accent" aria-hidden />
                          {n}
                        </li>
                      ))}
                    </ul>
                  </CardBody>
                </Card>
              </Reveal>
            )}

            {/* Technical details — tucked away for the curious */}
            <details className="group rounded-2xl border border-line bg-panel/60">
              <summary className="flex cursor-pointer list-none items-center justify-between gap-3 px-5 py-4 text-sm text-muted transition-colors hover:text-fg">
                <span className="flex items-center gap-2">
                  <MonitorCog className="size-4 text-faint" /> Technical details
                </span>
                <ChevronDown className="size-4 text-faint transition-transform group-open:rotate-180" />
              </summary>
              <div className="border-t border-line px-5 py-4">
                <dl className="grid gap-x-8 gap-y-3 text-sm sm:grid-cols-2">
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">Windows edition</dt>
                    <dd className="text-right font-mono text-[13px] text-fg">{v.host.edition || "unknown"}</dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">Runs virtual machines</dt>
                    <dd><TriPill value={v.host.hyperv_capable} /></dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">Virtualization turned on</dt>
                    <dd><TriPill value={v.host.hyperv_enabled} /></dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">CPU virtualization</dt>
                    <dd><TriPill value={v.host.virtualization_enabled} /></dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">GPU pass-through (IOMMU)</dt>
                    <dd><TriPill known={v.host.iommu_known} value={v.host.iommu_active} /></dd>
                  </div>
                </dl>
              </div>
            </details>

            {/* Actions */}
            <div className="flex flex-wrap gap-3 pb-6 pt-1">
              <Button variant="primary" onClick={() => void run()}>
                <RefreshCw className="size-4" /> Run the check again
              </Button>
              <Button onClick={() => void copyReport()}>
                {copied ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
                {copied ? "Copied" : "Copy report"}
              </Button>
              <Button onClick={saveReport}>
                <Download className="size-4" /> Save report
              </Button>
              <Button variant="ghost" onClick={quit}>
                <Power className="size-4" /> Quit
              </Button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
