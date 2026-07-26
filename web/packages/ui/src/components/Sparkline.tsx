import { useEffect, useId, useRef, useState } from "react";
import { cn } from "../cn";

type Tone = "accent" | "ok" | "warn" | "danger" | "muted";

const STROKE: Record<Tone, string> = {
  accent: "var(--color-accent)",
  ok: "var(--color-ok)",
  warn: "var(--color-warn)",
  danger: "var(--color-danger)",
  muted: "var(--color-faint)",
};

/**
 * Inline SVG trend line built from a REAL series (never synthesized). Values are
 * normalized min→max across the window; a flat series renders on the midline.
 * An optional soft area fill sits under the stroke. The line draws itself in on
 * mount (stroke-dashoffset via CSSOM — CSP `style-src 'self'` safe) and renders
 * fully drawn under `prefers-reduced-motion`.
 *
 * Pass an `ariaLabel` describing the trend; the SVG is otherwise decorative.
 */
export function Sparkline({
  data,
  tone = "accent",
  width = 132,
  height = 36,
  strokeWidth = 1.5,
  fill = true,
  className,
  ariaLabel,
}: {
  data: number[];
  tone?: Tone;
  width?: number;
  height?: number;
  strokeWidth?: number;
  fill?: boolean;
  className?: string;
  ariaLabel?: string;
}) {
  const gid = useId().replace(/:/g, "");
  const [drawn, setDrawn] = useState(false);
  const reduced = useRef(false);

  useEffect(() => {
    reduced.current = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduced.current) {
      setDrawn(true);
      return;
    }
    const t = requestAnimationFrame(() => setDrawn(true));
    return () => cancelAnimationFrame(t);
  }, []);

  const pad = strokeWidth + 1;
  if (data.length < 2) {
    // Not enough history to trend — a flat baseline keeps the layout stable.
    return (
      <svg
        className={cn("block", className)}
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role={ariaLabel ? "img" : undefined}
        aria-label={ariaLabel}
        aria-hidden={ariaLabel ? undefined : true}
      >
        <line
          x1={pad}
          y1={height / 2}
          x2={width - pad}
          y2={height / 2}
          stroke={STROKE[tone]}
          strokeOpacity={0.35}
          strokeWidth={strokeWidth}
          strokeLinecap="round"
        />
      </svg>
    );
  }

  const min = Math.min(...data);
  const max = Math.max(...data);
  const span = max - min || 1;
  const innerW = width - pad * 2;
  const innerH = height - pad * 2;
  const pts = data.map((v, i) => {
    const x = pad + (i / (data.length - 1)) * innerW;
    const y = pad + (1 - (v - min) / span) * innerH;
    return [x, y] as const;
  });

  const line = pts.map(([x, y], i) => `${i === 0 ? "M" : "L"}${x.toFixed(2)},${y.toFixed(2)}`).join(" ");
  const area = `${line} L${pts[pts.length - 1][0].toFixed(2)},${height - pad} L${pts[0][0].toFixed(2)},${height - pad} Z`;

  return (
    <svg
      className={cn("block", className)}
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role={ariaLabel ? "img" : undefined}
      aria-label={ariaLabel}
      aria-hidden={ariaLabel ? undefined : true}
    >
      <defs>
        <linearGradient id={`sl-${gid}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={STROKE[tone]} stopOpacity={0.22} />
          <stop offset="100%" stopColor={STROKE[tone]} stopOpacity={0} />
        </linearGradient>
      </defs>
      {fill && <path d={area} fill={`url(#sl-${gid})`} opacity={drawn ? 1 : 0} style={{ transition: "opacity 700ms ease" }} />}
      <path
        d={line}
        fill="none"
        stroke={STROKE[tone]}
        strokeWidth={strokeWidth}
        strokeLinecap="round"
        strokeLinejoin="round"
        pathLength={1}
        style={{
          strokeDasharray: 1,
          strokeDashoffset: drawn ? 0 : 1,
          transition: "stroke-dashoffset 900ms cubic-bezier(0.16,1,0.3,1)",
        }}
      />
      <circle cx={pts[pts.length - 1][0]} cy={pts[pts.length - 1][1]} r={strokeWidth + 0.6} fill={STROKE[tone]} opacity={drawn ? 1 : 0} style={{ transition: "opacity 500ms ease 500ms" }} />
    </svg>
  );
}
