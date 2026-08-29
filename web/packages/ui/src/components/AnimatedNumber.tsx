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
  // Pinned rather than inheriting the browser locale: the consoles format
  // money and dates as en-US everywhere else, and a viewer in another locale
  // would otherwise see "US$176.52" next to a "$25.94" from the same page.
  locale = "en-US",
  duration = 900,
  className,
  prefix = "",
  suffix = "",
}: AnimatedNumberProps) {
  const ref = useRef<HTMLSpanElement>(null);
  // The value currently on screen. Null until the intro count-up has played.
  const shown = useRef<number | null>(null);

  // Callers pass `format` as an inline object literal, so its identity changes
  // on every parent render. Keying the effect on its contents instead stops a
  // polling page from re-running the intro — which reset the text to zero and
  // counted up again on each poll, so a figure could be read mid-flight and
  // disagree with the same number rendered plainly elsewhere on the card.
  const formatKey = JSON.stringify(format ?? null);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    // Counts are integers, and the count-up must not invent precision the
    // value does not have: without this a "2 / 3" stat reads "1.998 / 3"
    // mid-flight. Money callers pass an explicit currency format and keep it.
    const fmt = new Intl.NumberFormat(
      locale,
      format ?? (Number.isInteger(value) ? { maximumFractionDigits: 0 } : undefined),
    );
    const render = (v: number) => {
      el.textContent = `${prefix}${fmt.format(v)}${suffix}`;
    };

    const from = shown.current;
    // Nothing moved: repaint in case only the formatting changed, and stop.
    if (from === value) {
      render(value);
      return;
    }

    const settle = () => {
      shown.current = value;
      render(value);
    };

    const reduced =
      typeof window !== "undefined" &&
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    if (reduced || typeof IntersectionObserver === "undefined") {
      settle();
      return;
    }

    let raf = 0;
    // First appearance counts up from zero; a later update travels from what is
    // already on screen, so a refreshed figure never dips back through nothing.
    const start0 = from ?? 0;

    const run = () => {
      const t0 = performance.now();
      const tick = (now: number) => {
        const t = Math.min(1, (now - t0) / duration);
        // ease-expo out
        const eased = 1 - Math.pow(1 - t, 3);
        if (t < 1) {
          render(start0 + (value - start0) * eased);
          raf = requestAnimationFrame(tick);
        } else settle();
      };
      raf = requestAnimationFrame(tick);
    };

    // Only the intro waits to be scrolled into view. An update to a number the
    // reader is already looking at should just move.
    if (from !== null) {
      run();
      return () => {
        if (raf) cancelAnimationFrame(raf);
      };
    }

    render(0);
    const io = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting) {
          io.disconnect();
          run();
        }
      },
      { threshold: 0.4 },
    );
    io.observe(el);

    return () => {
      io.disconnect();
      if (raf) cancelAnimationFrame(raf);
    };
    // `format` is tracked through formatKey on purpose; see the note above.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value, duration, locale, prefix, suffix, formatKey]);

  return <span ref={ref} className={cn("tnum", className)} />;
}
