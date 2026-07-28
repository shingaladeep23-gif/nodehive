import { useEffect, useRef, type ElementType } from "react";
import { cn } from "../cn";

export interface SplitRevealProps {
  text: string;
  as?: ElementType;
  className?: string;
}

// Splits text into word spans that stagger in on view. Per-index delay uses
// the sr-d0..sr-d20 utility classes from theme.css (NO inline style, CSP-safe).
const MAX_DELAY_STEP = 20;

export function SplitReveal({ text, as, className }: SplitRevealProps) {
  const Tag = (as ?? "span") as ElementType;
  const ref = useRef<HTMLElement>(null);
  const words = text.split(/(\s+)/);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const spans = el.querySelectorAll<HTMLElement>(".sr-word");

    if (typeof IntersectionObserver === "undefined") {
      spans.forEach((s) => s.classList.add("sr-in"));
      return;
    }

    const io = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting) {
          spans.forEach((s) => s.classList.add("sr-in"));
          io.disconnect();
        }
      },
      { threshold: 0.3 },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [text]);

  let wordIndex = -1;
  return (
    <Tag ref={ref} className={className}>
      {words.map((w, i) => {
        if (/^\s+$/.test(w)) return <span key={i}> </span>;
        wordIndex += 1;
        const delay = Math.min(wordIndex, MAX_DELAY_STEP);
        return (
          <span key={i} className={cn("sr-word", `sr-d${delay}`)}>
            {w}
          </span>
        );
      })}
    </Tag>
  );
}
