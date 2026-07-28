import { type ReactNode } from "react";
import { cn } from "../cn";
import { Sparkline } from "./Sparkline";

export interface StatProps {
  label: string;
  value: ReactNode;
  // Signed delta; sign drives ok/danger color. e.g. "+12.4%" or "-3".
  delta?: string;
  deltaTone?: "ok" | "danger" | "muted";
  spark?: number[];
  sparkTone?: "amber" | "graphite";
  className?: string;
}

// Label + big tabular-nums value + optional delta + optional sparkline.
export function Stat({
  label,
  value,
  delta,
  deltaTone,
  spark,
  sparkTone = "amber",
  className,
}: StatProps) {
  const tone =
    deltaTone ??
    (delta?.trim().startsWith("-")
      ? "danger"
      : delta?.trim().startsWith("+")
        ? "ok"
        : "muted");

  return (
    <div className={cn("flex flex-col gap-2", className)}>
      <span className="eyebrow">{label}</span>
      <div className="flex items-end justify-between gap-4">
        <span className="tnum text-h1 font-medium leading-none tracking-[-0.02em] text-ink">
          {value}
        </span>
        {spark && spark.length > 1 && (
          <Sparkline data={spark} tone={sparkTone} width={96} height={30} />
        )}
      </div>
      {delta && (
        <span
          className={cn(
            "tnum text-small font-medium",
            tone === "ok" && "text-ok",
            tone === "danger" && "text-danger",
            tone === "muted" && "text-muted",
          )}
        >
          {delta}
        </span>
      )}
    </div>
  );
}
