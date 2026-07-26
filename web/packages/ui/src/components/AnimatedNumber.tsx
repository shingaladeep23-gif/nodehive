import { useEffect, useRef, useState } from "react";
import { cn } from "../cn";

/**
 * Count-up for a metric value. Animates from the previous value to the current
 * one (from 0 on first mount) with an expo ease, using rAF only — no timers left
 * running, no layout thrash. Renders the final value immediately under
 * `prefers-reduced-motion`. Always tabular-nums so the width doesn't jitter.
 *
 * `format` maps the animated number to display text (currency, counts, etc.);
 * the interpolated value is passed through it every frame.
 */
export function AnimatedNumber({
  value,
  format = (n) => String(Math.round(n)),
  durationMs = 850,
  className,
}: {
  value: number;
  format?: (n: number) => string;
  durationMs?: number;
  className?: string;
}) {
  const [display, setDisplay] = useState(value);
  const prev = useRef(value);
  const raf = useRef(0);

  useEffect(() => {
    const from = prev.current;
    const to = value;
    prev.current = value;
    if (from === to) {
      setDisplay(to);
      return;
    }
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      setDisplay(to);
      return;
    }
    const start = performance.now();
    const tick = (now: number) => {
      const t = Math.min((now - start) / durationMs, 1);
      const eased = 1 - Math.pow(1 - t, 3);
      setDisplay(from + (to - from) * eased);
      if (t < 1) raf.current = requestAnimationFrame(tick);
    };
    raf.current = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf.current);
  }, [value, durationMs]);

  return <span className={cn("tabular-nums", className)}>{format(display)}</span>;
}
