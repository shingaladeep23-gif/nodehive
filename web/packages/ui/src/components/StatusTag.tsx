import type { ReactNode } from "react";
import { cn } from "../cn";

type Tone = "accent" | "ok" | "warn" | "danger" | "neutral";

const STYLE: Record<Tone, string> = {
  accent: "bg-accent/10 text-accent border-accent/40",
  ok: "bg-ok-dim text-ok border-ok/40",
  warn: "bg-warn-dim text-warn border-warn/40",
  danger: "bg-danger-dim text-danger border-danger/40",
  neutral: "bg-panel-2 text-muted border-line",
};

/**
 * Small "● label" pill for non-state signals — live polling, "reported by host",
 * attestation status. Sibling to StatePill (which maps the instance/host FSM);
 * StatusTag is for free-form operational labels. The leading dot can pulse.
 */
export function StatusTag({
  label,
  tone = "neutral",
  pulse,
  className,
}: {
  label: ReactNode;
  tone?: Tone;
  pulse?: boolean;
  className?: string;
}) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium tracking-wide",
        STYLE[tone],
        className,
      )}
    >
      <span className="relative flex size-1.5" aria-hidden>
        {pulse && <span className="absolute inline-flex size-full rounded-full bg-current opacity-60 nh-pulse-soft" />}
        <span className="relative inline-flex size-1.5 rounded-full bg-current" />
      </span>
      {label}
    </span>
  );
}
