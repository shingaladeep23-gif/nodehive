import { useId } from "react";
import { cn } from "../cn";

export interface SparklineProps {
  data: number[];
  width?: number;
  height?: number;
  // "amber" for live/positive series, "graphite" for neutral.
  tone?: "amber" | "graphite";
  strokeWidth?: number;
  // Animate the stroke drawing in on mount via CSS class.
  animate?: boolean;
  className?: string;
  fill?: boolean;
}

// Inline SVG polyline trend. Geometry via points attr (CSP-safe, no inline style).
export function Sparkline({
  data,
  width = 120,
  height = 36,
  tone = "amber",
  strokeWidth = 1.75,
  animate = false,
  className,
  fill = false,
}: SparklineProps) {
  const id = useId();
  const pad = strokeWidth;
  const n = data.length;

  if (n < 2) {
    return (
      <svg
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        className={className}
        aria-hidden="true"
      />
    );
  }

  const min = Math.min(...data);
  const max = Math.max(...data);
  const span = max - min || 1;
  const innerW = width - pad * 2;
  const innerH = height - pad * 2;

  const points = data.map((v, i) => {
    const x = pad + (i / (n - 1)) * innerW;
    const y = pad + innerH - ((v - min) / span) * innerH;
    return [x, y] as const;
  });

  const line = points.map(([x, y]) => `${x.toFixed(2)},${y.toFixed(2)}`).join(" ");
  const areaPath =
    `M ${points[0][0].toFixed(2)},${(height - pad).toFixed(2)} ` +
    points.map(([x, y]) => `L ${x.toFixed(2)},${y.toFixed(2)}`).join(" ") +
    ` L ${points[n - 1][0].toFixed(2)},${(height - pad).toFixed(2)} Z`;

  // Approximate path length for the draw-in dash animation.
  let length = 0;
  for (let i = 1; i < points.length; i++) {
    length += Math.hypot(
      points[i][0] - points[i - 1][0],
      points[i][1] - points[i - 1][1],
    );
  }
  const stroke = tone === "amber" ? "var(--color-amber)" : "var(--color-faint)";

  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      className={cn("overflow-visible", className)}
      aria-hidden="true"
      preserveAspectRatio="none"
    >
      {fill && (
        <>
          <defs>
            <linearGradient id={`sg-${id}`} x1="0" y1="0" x2="0" y2="1">
              <stop
                offset="0%"
                stopColor={stroke}
                stopOpacity={tone === "amber" ? 0.16 : 0.1}
              />
              <stop offset="100%" stopColor={stroke} stopOpacity="0" />
            </linearGradient>
          </defs>
          <path d={areaPath} fill={`url(#sg-${id})`} />
        </>
      )}
      <polyline
        points={line}
        fill="none"
        stroke={stroke}
        strokeWidth={strokeWidth}
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeDasharray={animate ? Math.ceil(length) : undefined}
        strokeDashoffset={animate ? Math.ceil(length) : undefined}
        className={animate ? "sparkline-draw" : undefined}
      />
    </svg>
  );
}
