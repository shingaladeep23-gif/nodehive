import type { ReactNode } from "react";
import { cn } from "../cn";

type Tone = "default" | "accent" | "ok" | "warn" | "danger";

const ICON_TONE: Record<Tone, string> = {
  default: "text-muted",
  accent: "text-accent",
  ok: "text-ok",
  warn: "text-warn",
  danger: "text-danger",
};

/**
 * Big-number / small-label stat tile. Optional leading `icon` and a `tone` that
 * tints the icon chip; `accent` also renders the value in the hive gradient.
 * A hairline top edge + hover lift give it depth without extra chrome.
 */
export function Stat({
  label,
  value,
  sub,
  icon,
  tone = "default",
  chart,
  className,
}: {
  label: ReactNode;
  value: ReactNode;
  sub?: ReactNode;
  icon?: ReactNode;
  tone?: Tone;
  /** Optional trend slot (e.g. a <Sparkline/>) rendered full-width under the value. */
  chart?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "group relative overflow-hidden rounded-xl border border-line bg-panel px-5 py-4 transition-colors duration-200 hover:border-line-strong",
        className,
      )}
    >
      <div className="flex items-start justify-between gap-3">
        <div className="font-mono text-[11px] font-medium uppercase tracking-wider text-muted">{label}</div>
        {icon && (
          <span className={cn("shrink-0 [&>svg]:size-4", ICON_TONE[tone])} aria-hidden>
            {icon}
          </span>
        )}
      </div>
      <div
        className={cn(
          "mt-1.5 font-mono text-2xl font-semibold tracking-tight text-fg",
          tone === "accent" && "nh-gradient-text",
        )}
      >
        {value}
      </div>
      {sub && <div className="mt-0.5 text-[13px] text-muted">{sub}</div>}
      {chart && <div className="mt-3 -mb-1">{chart}</div>}
    </div>
  );
}
