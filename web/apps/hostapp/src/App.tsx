import { useCallback, useEffect, useState } from "react";
import {
  Check,
  Copy,
  Cpu,
  Download,
  MonitorCog,
  Power,
  RefreshCw,
  TriangleAlert,
  X,
} from "lucide-react";
import { Banner, Button, Card, CardBody, CardHeader, Logo, Spinner, StatePill, cn } from "@nodehive/ui";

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

// ---- pieces ----

function TriPill({ known, value }: { known?: boolean; value: boolean }) {
  if (known === false) return <StatePill state="unknown" tone="neutral" />;
  return value ? <StatePill state="yes" tone="ok" /> : <StatePill state="no" tone="danger" />;
}

const VERDICT_STYLE: Record<View["verdict"], { box: string; title: string }> = {
  READY: { box: "border-ok/50 bg-ok-dim", title: "Ready to host" },
  NEEDS_SETUP: { box: "border-warn/50 bg-warn-dim", title: "Needs setup" },
  REJECT: { box: "border-danger/50 bg-danger-dim", title: "Not ready" },
};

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

  return (
    <div className="nh-grid-bg nh-grid-fade min-h-screen">
      <div className="mx-auto max-w-3xl px-6 py-10">
        <header className="mb-8 flex items-center justify-between">
          <div>
            <Logo />
            <h1 className="mt-3 font-mono text-lg font-semibold tracking-tight">Host Compatibility</h1>
            <p className="mt-1 text-[13px] text-muted">
              Checks whether this machine can host GPU instances. Nothing is installed or changed.
            </p>
          </div>
          <Button variant="ghost" onClick={quit} aria-label="Quit">
            <X className="size-4" /> Quit
          </Button>
        </header>

        {running && <Spinner label="detecting hardware & dependencies…" className="py-24" />}
        {!running && error && <Banner tone="danger">{error}</Banner>}

        {!running && view && (
          <div className="space-y-5">
            <div className={cn("flex items-start gap-4 rounded-xl border p-5", VERDICT_STYLE[view.verdict].box)}>
              <span
                className={cn(
                  "flex size-10 shrink-0 items-center justify-center rounded-full border",
                  view.verdict === "READY" && "border-ok text-green-400",
                  view.verdict === "NEEDS_SETUP" && "border-warn text-amber-400",
                  view.verdict === "REJECT" && "border-danger text-red-400",
                )}
                aria-hidden
              >
                {view.verdict === "READY" ? <Check className="size-5" /> : <TriangleAlert className="size-5" />}
              </span>
              <div>
                <h2 className="font-mono text-lg font-semibold">{VERDICT_STYLE[view.verdict].title}</h2>
                <p className="mt-0.5 text-sm text-muted">{view.verdict_label}</p>
                {view.collect_error && (
                  <p className="mt-1 text-[13px] text-amber-300">
                    Detection ran degraded: {view.collect_error}
                  </p>
                )}
              </div>
            </div>

            <Card>
              <CardHeader title={<span className="flex items-center gap-2"><MonitorCog className="size-4 text-accent" /> This machine</span>} />
              <CardBody>
                <dl className="grid grid-cols-2 gap-x-8 gap-y-3 text-sm">
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">Windows edition</dt>
                    <dd className="text-right font-mono text-[13px]">{view.host.edition || "unknown"}</dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">Hyper-V capable</dt>
                    <dd><TriPill value={view.host.hyperv_capable} /></dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">Hyper-V enabled</dt>
                    <dd><TriPill value={view.host.hyperv_enabled} /></dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">CPU virtualization</dt>
                    <dd><TriPill value={view.host.virtualization_enabled} /></dd>
                  </div>
                  <div className="flex items-center justify-between gap-3">
                    <dt className="text-muted">IOMMU active</dt>
                    <dd><TriPill known={view.host.iommu_known} value={view.host.iommu_active} /></dd>
                  </div>
                </dl>
              </CardBody>
            </Card>

            <Card>
              <CardHeader title={<span className="flex items-center gap-2"><Cpu className="size-4 text-accent" /> Graphics adapters</span>} />
              <CardBody className="space-y-3">
                {(view.adapters ?? []).length === 0 && (
                  <p className="text-sm text-muted">No graphics adapters detected.</p>
                )}
                {(view.adapters ?? []).map((a, i) => (
                  <div key={i} className="rounded-lg border border-line bg-panel-2 p-4">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-sm font-semibold">{a.model}</span>
                      <StatePill state={a.kind} tone={a.kind === "discrete" ? "accent" : "neutral"} />
                      {a.dda_assignable ? (
                        <StatePill state="DDA-assignable" tone="ok" />
                      ) : (
                        <StatePill state="not assignable" tone="neutral" />
                      )}
                    </div>
                    <p className="mt-2 font-mono text-[12px] text-muted">
                      {a.vram_mb > 0 && <>VRAM {(a.vram_mb / 1024).toFixed(0)} GB · </>}
                      driver {a.driver_version || "?"} · CUDA {a.cuda_version || "?"}
                      {a.brand && <> · {a.brand}</>}
                    </p>
                  </div>
                ))}
              </CardBody>
            </Card>

            {(view.blockers ?? []).length > 0 && (
              <Card>
                <CardHeader
                  title="How to get this machine ready"
                  subtitle="Work through these in order; re-run the check after each fix."
                />
                <CardBody className="space-y-4">
                  {(view.blockers ?? []).map((b, i) => (
                    <div
                      key={b.code + i}
                      className={cn(
                        "rounded-lg border p-4",
                        b.fix === "none" ? "border-danger/40 bg-danger-dim" : "border-warn/40 bg-warn-dim",
                      )}
                    >
                      <div className="flex items-center gap-2">
                        <StatePill state={b.fix_label} tone={b.fix === "none" ? "danger" : "warn"} />
                      </div>
                      <p className="mt-2 text-sm text-fg">{b.detail}</p>
                      {b.steps.length > 0 && (
                        <ol className="mt-3 space-y-1.5">
                          {b.steps.map((s, j) => (
                            <li key={j} className="flex gap-2.5 text-[13px] text-muted">
                              <span className="font-mono text-faint">{j + 1}.</span>
                              {s}
                            </li>
                          ))}
                        </ol>
                      )}
                    </div>
                  ))}
                </CardBody>
              </Card>
            )}

            {(view.notes ?? []).length > 0 && (
              <Card>
                <CardHeader title="Notes" subtitle="Informational — not blockers." />
                <CardBody>
                  <ul className="space-y-2">
                    {(view.notes ?? []).map((n, i) => (
                      <li key={i} className="flex gap-2.5 text-[13px] text-muted">
                        <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-accent" aria-hidden />
                        {n}
                      </li>
                    ))}
                  </ul>
                </CardBody>
              </Card>
            )}

            <div className="flex flex-wrap gap-3 pb-6">
              <Button variant="primary" onClick={() => void run()}>
                <RefreshCw className="size-4" /> Re-run check
              </Button>
              <Button onClick={() => void copyReport()}>
                {copied ? <Check className="size-4 text-green-400" /> : <Copy className="size-4" />}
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
