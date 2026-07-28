import { useCallback, useEffect, useRef, useState } from "react";
import {
  Cpu,
  MonitorCheck,
  Power,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  TriangleAlert,
  Wrench,
} from "lucide-react";
import {
  Banner,
  Button,
  Card,
  Eyebrow,
  Logo,
  Panel,
  Reveal,
  Skeleton,
  StatusTag,
  Stepper,
  SwarmField,
  cn,
} from "@nodehive/ui";
import type { StatusState } from "@nodehive/ui";
import {
  apiCheck,
  apiPing,
  apiQuit,
  apiQuitBeacon,
  type View,
  type Verdict,
} from "./api";

// ---- verdict presentation (semantic tone, one accent, no glow) ----

const VERDICT: Record<
  Verdict,
  {
    eyebrow: string;
    title: string;
    icon: typeof Sparkles;
    tag: StatusState;
    tagText: string;
  }
> = {
  READY: {
    eyebrow: "You are ready",
    title: "This PC can host",
    icon: Sparkles,
    tag: "ok",
    tagText: "Ready",
  },
  NEEDS_SETUP: {
    eyebrow: "Almost there",
    title: "A little setup needed",
    icon: Wrench,
    tag: "warn",
    tagText: "Setup needed",
  },
  REJECT: {
    eyebrow: "Not this machine",
    title: "This PC cannot host yet",
    icon: TriangleAlert,
    tag: "danger",
    tagText: "Not supported",
  },
};

// A host capability fact rendered as a clean status row.
function FactRow({
  label,
  known = true,
  value,
  detail,
}: {
  label: string;
  known?: boolean;
  value: boolean;
  detail?: string;
}) {
  let state: StatusState = value ? "ok" : "danger";
  let text = value ? "Yes" : "No";
  if (!known) {
    state = "idle";
    text = "Unknown";
  }
  return (
    <div className="flex items-center justify-between gap-4 border-b border-line py-3 last:border-b-0">
      <div className="min-w-0">
        <div className="text-body text-ink">{label}</div>
        {detail && <div className="text-small text-muted">{detail}</div>}
      </div>
      <StatusTag state={state}>{text}</StatusTag>
    </div>
  );
}

function GB(vramMb: number): string {
  return (vramMb / 1024).toFixed(0);
}

export function App() {
  const [view, setView] = useState<View | null>(null);
  const [error, setError] = useState("");
  const [running, setRunning] = useState(true);
  const abortRef = useRef<AbortController | null>(null);

  const run = useCallback(async () => {
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;
    setRunning(true);
    setError("");
    try {
      setView(await apiCheck(ctrl.signal));
    } catch (e) {
      if (ctrl.signal.aborted) return;
      setError(e instanceof Error ? e.message : "compatibility check failed");
    } finally {
      if (!ctrl.signal.aborted) setRunning(false);
    }
  }, []);

  useEffect(() => {
    void run();
    return () => abortRef.current?.abort();
  }, [run]);

  // Keep the Go process alive while this window exists; tell it when we close.
  useEffect(() => {
    apiPing();
    const t = window.setInterval(apiPing, 15000);
    const bye = () => apiQuitBeacon();
    window.addEventListener("pagehide", bye);
    return () => {
      window.clearInterval(t);
      window.removeEventListener("pagehide", bye);
    };
  }, []);

  function quit() {
    apiQuit();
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
      <SwarmField
        className="nh-hero-backdrop"
        nodeCount={44}
        liveFraction={0.1}
      />

      <div className="relative z-10 mx-auto max-w-3xl px-6 py-10 sm:py-14">
        <header className="mb-12 flex items-center justify-between">
          <Logo />
          <Button variant="quiet" size="sm" onClick={quit} icon={<Power size={15} />}>
            Quit
          </Button>
        </header>

        <Reveal as="section" className="mb-10">
          <Eyebrow bracket className="mb-4 text-amber-ink">
            Host compatibility
          </Eyebrow>
          <h1 className="text-display text-ink">
            Turn your gaming PC into a NodeHive host.
          </h1>
          <p className="mt-4 max-w-xl text-body text-muted">
            This read-only check inspects your PC and tells you whether it can
            serve GPU instances. Nothing is installed, and nothing on your
            machine is changed.
          </p>
        </Reveal>

        {running && (
          <div className="space-y-4">
            <Skeleton className="h-28 rounded-panel" />
            <Skeleton className="h-40 rounded-card" />
          </div>
        )}

        {!running && error && (
          <Banner tone="danger" title="Could not reach the checker">
            {error}. Close this window fully, open the app again, then re-run the
            check.
          </Banner>
        )}

        {!running && v && cfg && (
          <div className="space-y-6">
            {/* Verdict hero */}
            <Reveal>
              <Panel className="flex items-start gap-5">
                <span
                  aria-hidden="true"
                  className={cn(
                    "grid size-12 shrink-0 place-items-center rounded-card border border-line",
                    v.verdict === "READY" ? "bg-amber text-on-amber" : "bg-panel-2 text-muted",
                  )}
                >
                  <cfg.icon size={22} strokeWidth={1.75} />
                </span>
                <div className="min-w-0">
                  <div className="mb-2 flex flex-wrap items-center gap-3">
                    <span className="eyebrow text-muted">{cfg.eyebrow}</span>
                    <StatusTag state={cfg.tag}>{cfg.tagText}</StatusTag>
                  </div>
                  <h2 className="text-h1 text-ink">{cfg.title}</h2>
                  <p className="mt-2 text-body text-muted">{v.verdict_label}</p>
                  {v.collect_error && (
                    <p className="mt-3 text-small text-warn">
                      The check ran with limited access: {v.collect_error}
                    </p>
                  )}
                </div>
              </Panel>
            </Reveal>

            {/* Guided fixes */}
            {blockers.length > 0 && (
              <Reveal>
                <Card>
                  <div className="mb-1 flex items-center gap-2">
                    <Wrench size={16} strokeWidth={1.75} className="text-amber-ink" />
                    <h3 className="text-h3 text-ink">How to get this PC ready</h3>
                  </div>
                  <p className="mb-5 text-small text-muted">
                    Work through these in order. Run the check again after each
                    one. There is no need to do them all at once.
                  </p>
                  <div className="space-y-5">
                    {blockers.map((b, i) => (
                      <div
                        key={b.code + i}
                        className="rounded-card border border-line bg-panel-2 p-5"
                      >
                        <div className="mb-3 flex flex-wrap items-center gap-3">
                          <StatusTag
                            state={b.fix === "none" ? "danger" : "warn"}
                          >
                            {b.fix_label}
                          </StatusTag>
                          <span className="tnum font-mono text-eyebrow uppercase tracking-[0.18em] text-faint">
                            {b.code}
                          </span>
                        </div>
                        <p className="mb-4 text-body text-ink">{b.detail}</p>
                        {b.steps.length > 0 && (
                          <Stepper
                            current={b.steps.length}
                            steps={b.steps.map((s) => ({ label: s }))}
                          />
                        )}
                      </div>
                    ))}
                  </div>
                </Card>
              </Reveal>
            )}

            {/* Detected graphics */}
            {adapters.length > 0 && (
              <Reveal>
                <Card>
                  <div className="mb-1 flex items-center gap-2">
                    <Cpu size={16} strokeWidth={1.75} className="text-amber-ink" />
                    <h3 className="text-h3 text-ink">Detected graphics</h3>
                  </div>
                  <p className="mb-5 text-small text-muted">
                    {discrete.length > 0
                      ? "The discrete GPU below is what renters pay to use."
                      : "No dedicated GPU was found. A discrete GPU is what earns."}
                  </p>
                  <div className="grid gap-4 sm:grid-cols-2">
                    {adapters.map((a, i) => (
                      <div
                        key={a.model + i}
                        className={cn(
                          "rounded-card border p-5",
                          a.integrated
                            ? "border-line bg-panel-2"
                            : "border-line-strong bg-panel-2",
                        )}
                      >
                        <div className="mb-3 flex flex-wrap items-center gap-2">
                          <span className="text-body font-medium text-ink">
                            {a.model}
                          </span>
                          <StatusTag
                            state={a.dda_assignable ? "ok" : "idle"}
                          >
                            {a.dda_assignable ? "Assignable" : a.kind}
                          </StatusTag>
                        </div>
                        <dl className="grid grid-cols-2 gap-x-4 gap-y-2 font-mono text-small text-muted">
                          {a.vram_mb > 0 && (
                            <div>
                              <dt className="text-faint">VRAM</dt>
                              <dd className="tnum text-ink">{GB(a.vram_mb)} GB</dd>
                            </div>
                          )}
                          <div>
                            <dt className="text-faint">Driver</dt>
                            <dd className="tnum text-ink">
                              {a.driver_version || "unknown"}
                            </dd>
                          </div>
                          {a.cuda_version && (
                            <div>
                              <dt className="text-faint">CUDA</dt>
                              <dd className="tnum text-ink">{a.cuda_version}</dd>
                            </div>
                          )}
                          <div>
                            <dt className="text-faint">Kind</dt>
                            <dd className="text-ink">{a.kind}</dd>
                          </div>
                        </dl>
                      </div>
                    ))}
                  </div>
                </Card>
              </Reveal>
            )}

            {/* Host capability facts */}
            <Reveal>
              <Card>
                <div className="mb-4 flex items-center gap-2">
                  <MonitorCheck size={16} strokeWidth={1.75} className="text-amber-ink" />
                  <h3 className="text-h3 text-ink">Host capabilities</h3>
                </div>
                <FactRow
                  label="Windows edition"
                  known
                  value={!!v.host.edition}
                  detail={v.host.edition || "unknown"}
                />
                <FactRow
                  label="Runs virtual machines (Hyper-V)"
                  value={v.host.hyperv_capable}
                />
                <FactRow
                  label="Virtualization turned on"
                  value={v.host.hyperv_enabled}
                />
                <FactRow
                  label="CPU virtualization (firmware)"
                  value={v.host.virtualization_enabled}
                />
                <FactRow
                  label="GPU pass-through (IOMMU)"
                  known={v.host.iommu_known}
                  value={v.host.iommu_active}
                />
              </Card>
            </Reveal>

            {/* Notes */}
            {notes.length > 0 && (
              <Reveal>
                <Card>
                  <div className="mb-4 flex items-center gap-2">
                    <ShieldCheck size={16} strokeWidth={1.75} className="text-amber-ink" />
                    <h3 className="text-h3 text-ink">Good to know</h3>
                  </div>
                  <ul className="space-y-3">
                    {notes.map((n, i) => (
                      <li
                        key={i}
                        className="flex gap-3 text-small leading-relaxed text-muted"
                      >
                        <span
                          className="mt-2 size-1.5 shrink-0 rounded-pill bg-amber"
                          aria-hidden="true"
                        />
                        <span>{n}</span>
                      </li>
                    ))}
                  </ul>
                </Card>
              </Reveal>
            )}

            {/* Actions */}
            <div className="flex flex-wrap gap-3 pb-8 pt-2">
              <Button
                variant="primary"
                onClick={() => void run()}
                icon={<RefreshCw size={16} />}
              >
                Run the check again
              </Button>
              <Button variant="ghost" onClick={quit} icon={<Power size={16} />}>
                Quit
              </Button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
