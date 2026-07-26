import type { ReactNode } from "react";
import { cn } from "../cn";

type Tone = "accent" | "ok" | "warn" | "danger";

const FILL: Record<Tone, string> = {
  accent: "nh-gradient-bg-3",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
};

/**
 * Slim horizontal meter with an optional label row. The fill width is a computed
 * percentage set through the `style` prop (CSSOM — CSP-safe). Used for spend-cap
 * consumption, credit runway, availability, and VRAM.
 */
export function Gauge({
  value,
  max,
  label,
  caption,
  tone = "accent",
  className,
}: {
  value: number;
  max: number;
  label?: ReactNode;
  caption?: ReactNode;
  tone?: Tone;
  className?: string;
}) {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0;
  return (
    <div className={className}>
      {(label || caption) && (
        <div className="mb-1.5 flex items-baseline justify-between gap-3">
          {label && <span className="text-[13px] text-muted">{label}</span>}
          {caption && <span className="font-mono text-[12px] text-faint">{caption}</span>}
        </div>
      )}
      <div className="h-2 overflow-hidden rounded-full bg-panel-2">
        <div
          className={cn("h-full rounded-full transition-[width] duration-700 ease-[cubic-bezier(0.16,1,0.3,1)]", FILL[tone])}
          style={{ width: `${pct}%` }}
        />
      </div>
    </div>
  );
}
