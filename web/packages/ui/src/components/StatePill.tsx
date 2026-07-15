import { cn } from "../cn";

/** Fixed color semantics across all surfaces:
 *  green = running/ok, amber = transitional/needs-attention, red = failed/blocked, gray = terminal/idle. */
const STATE_STYLES: Record<string, string> = {
  ok: "bg-ok-dim text-green-400 border-ok/40",
  warn: "bg-warn-dim text-amber-400 border-warn/40",
  danger: "bg-danger-dim text-red-400 border-danger/40",
  neutral: "bg-panel-2 text-muted border-line",
  accent: "bg-accent/10 text-accent border-accent/40",
};

const INSTANCE_STATE_TONE: Record<string, keyof typeof STATE_STYLES> = {
  RUNNING: "ok",
  READY: "ok",
  ONLINE: "ok",
  REQUESTED: "warn",
  SCHEDULED: "warn",
  PROVISIONING: "warn",
  DELETING: "warn",
  DRAINING: "warn",
  NEEDS_SETUP: "warn",
  FAILED: "danger",
  NOT_READY: "danger",
  UNREACHABLE: "danger",
  OFFLINE: "danger",
  DESTROYED: "neutral",
  RETIRED: "neutral",
};

export function StatePill({
  state,
  tone,
  pulse,
  className,
}: {
  state: string;
  tone?: keyof typeof STATE_STYLES;
  pulse?: boolean;
  className?: string;
}) {
  const resolved = tone ?? INSTANCE_STATE_TONE[state.toUpperCase()] ?? "neutral";
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium tracking-wide",
        STATE_STYLES[resolved],
        className,
      )}
    >
      <span
        className={cn("size-1.5 rounded-full bg-current", pulse && "animate-pulse")}
        aria-hidden
      />
      {state}
    </span>
  );
}
