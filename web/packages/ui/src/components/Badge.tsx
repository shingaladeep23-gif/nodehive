import { cn } from "../cn";

type Tone = "neutral" | "amber" | "ok" | "warn" | "danger";

export interface BadgeProps extends React.HTMLAttributes<HTMLSpanElement> {
  tone?: Tone;
}

const tones: Record<Tone, string> = {
  neutral: "bg-panel-2 text-muted border-line",
  amber: "bg-amber-dim text-amber-ink border-line",
  ok: "bg-ok-dim text-ok border-line",
  warn: "bg-warn-dim text-warn border-line",
  danger: "bg-danger-dim text-danger border-line",
};

// Small pill label. Semantic tones only where meaningful.
export function Badge({ tone = "neutral", className, ...rest }: BadgeProps) {
  return (
    <span
      className={cn(
        "inline-flex items-center rounded-pill border px-2.5 py-0.5 text-small font-medium",
        tones[tone],
        className,
      )}
      {...rest}
    />
  );
}
