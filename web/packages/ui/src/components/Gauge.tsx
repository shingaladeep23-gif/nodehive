import { type ReactNode } from "react";
import { cn } from "../cn";

export interface GaugeProps {
  // 0..1 fill fraction.
  value: number;
  size?: number;
  strokeWidth?: number;
  label?: ReactNode;
  tone?: "amber" | "graphite";
  className?: string;
}

// SVG arc gauge (270deg sweep). Fill via stroke-dasharray geometry, no inline style.
export function Gauge({
  value,
  size = 120,
  strokeWidth = 10,
  label,
  tone = "amber",
  className,
}: GaugeProps) {
  const v = Math.max(0, Math.min(1, value));
  const r = (size - strokeWidth) / 2;
  const cx = size / 2;
  const cy = size / 2;
  const sweep = 270; // degrees of the visible arc
  const startAngle = 135; // begins bottom-left, opens at bottom

  const polar = (angleDeg: number) => {
    const a = ((angleDeg - 90) * Math.PI) / 180;
    return [cx + r * Math.cos(a), cy + r * Math.sin(a)] as const;
  };

  const [sx, sy] = polar(startAngle);
  const [ex, ey] = polar(startAngle + sweep);
  const largeArc = sweep > 180 ? 1 : 0;
  const track = `M ${sx.toFixed(2)} ${sy.toFixed(2)} A ${r} ${r} 0 ${largeArc} 1 ${ex.toFixed(2)} ${ey.toFixed(2)}`;

  const arcLen = (sweep / 360) * (2 * Math.PI * r);
  const stroke = tone === "amber" ? "var(--color-amber)" : "var(--color-ink)";

  return (
    <div
      className={cn("relative inline-flex items-center justify-center", className)}
    >
      <svg
        width={size}
        height={size}
        viewBox={`0 0 ${size} ${size}`}
        aria-hidden="true"
      >
        <path
          d={track}
          fill="none"
          stroke="var(--color-line-strong)"
          strokeWidth={strokeWidth}
          strokeLinecap="round"
        />
        <path
          d={track}
          fill="none"
          stroke={stroke}
          strokeWidth={strokeWidth}
          strokeLinecap="round"
          strokeDasharray={`${(arcLen * v).toFixed(2)} ${arcLen.toFixed(2)}`}
        />
      </svg>
      {label != null && (
        <div className="absolute inset-0 flex items-center justify-center">
          <span className="tnum text-h2 font-medium text-ink">{label}</span>
        </div>
      )}
    </div>
  );
}
