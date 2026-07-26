import { type ElementType, type ReactNode, type Ref, useEffect, useRef, useState } from "react";
import { cn } from "../cn";

/**
 * Entrance motion, CSP-safe. The element starts translated + transparent and
 * transitions to place the first time it scrolls into view (IntersectionObserver
 * toggles a class — no `<style>` injection, no keyframes needed). Honors
 * `prefers-reduced-motion` by rendering visible immediately.
 *
 * `delayMs` staggers siblings; it is applied via the CSSOM (`style` prop, which
 * React sets through `element.style` — allowed under `style-src 'self'`).
 */
export function Reveal({
  children,
  className,
  delayMs = 0,
  as,
}: {
  children: ReactNode;
  className?: string;
  delayMs?: number;
  as?: ElementType;
}) {
  const Tag = (as ?? "div") as ElementType;
  const ref = useRef<HTMLElement>(null);
  const [shown, setShown] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      setShown(true);
      return;
    }
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) {
          if (e.isIntersecting) {
            setShown(true);
            io.disconnect();
          }
        }
      },
      { rootMargin: "0px 0px -8% 0px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, []);

  return (
    <Tag
      ref={ref as Ref<HTMLElement>}
      style={delayMs ? { transitionDelay: `${delayMs}ms` } : undefined}
      className={cn(
        "transition-[opacity,transform] duration-500 ease-[cubic-bezier(0.16,1,0.3,1)]",
        shown ? "translate-y-0 opacity-100" : "translate-y-3 opacity-0",
        className,
      )}
    >
      {children}
    </Tag>
  );
}
