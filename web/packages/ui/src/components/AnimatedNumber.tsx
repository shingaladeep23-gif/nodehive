import { useEffect, useRef } from "react";
import { cn } from "../cn";

export interface AnimatedNumberProps {
  value: number;
  // Intl.NumberFormat options (e.g. { style: "currency", currency: "USD" }).
  format?: Intl.NumberFormatOptions;
  locale?: string;
  duration?: number;
  className?: string;
  prefix?: string;
  suffix?: string;
}

// Count-up on first view (IntersectionObserver). Animates textContent only,
// never inline style. Respects prefers-reduced-motion (renders final value).
export function AnimatedNumber({
  value,
  format,
  locale,
  duration = 900,
  className,
  prefix = "",
  suffix = "",
}: AnimatedNumberProps) {
  const ref = useRef<HTMLSpanElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fmt = new Intl.NumberFormat(locale, format);
    const render = (v: number) => {
      el.textContent = `${prefix}${fmt.format(v)}${suffix}`;
    };

    const reduced =
      typeof window !== "undefined" &&
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    if (reduced || typeof IntersectionObserver === "undefined") {
      render(value);
      return;
    }

    render(0);
    let raf = 0;
    let started = false;

    const run = () => {
      const start = performance.now();
      const tick = (now: number) => {
        const t = Math.min(1, (now - start) / duration);
        // ease-expo out
        const eased = 1 - Math.pow(1 - t, 3);
        render(value * eased);
        if (t < 1) raf = requestAnimationFrame(tick);
        else render(value);
      };
      raf = requestAnimationFrame(tick);
    };

    const io = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting && !started) {
          started = true;
          run();
          io.disconnect();
        }
      },
      { threshold: 0.4 },
    );
    io.observe(el);

    return () => {
      io.disconnect();
      if (raf) cancelAnimationFrame(raf);
    };
  }, [value, duration, locale, prefix, suffix, format]);

  return <span ref={ref} className={cn("tnum", className)} />;
}
