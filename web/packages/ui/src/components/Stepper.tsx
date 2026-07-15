import { Check } from "lucide-react";
import { cn } from "../cn";

/** Provisioning stepper: past = check, current = pulsing accent, future = dim. */
export function Stepper({
  steps,
  current,
  failed,
  className,
}: {
  steps: string[];
  current: number;
  failed?: boolean;
  className?: string;
}) {
  return (
    <ol className={cn("flex flex-wrap items-center gap-y-2", className)}>
      {steps.map((step, i) => {
        const done = i < current;
        const active = i === current;
        return (
          <li key={step} className="flex items-center">
            <span
              className={cn(
                "flex size-6 items-center justify-center rounded-full border font-mono text-[11px]",
                done && "border-ok/50 bg-ok-dim text-green-400",
                active && !failed && "border-accent bg-accent/10 text-accent",
                active && failed && "border-danger bg-danger-dim text-red-400",
                !done && !active && "border-line bg-panel-2 text-faint",
              )}
              aria-hidden
            >
              {done ? <Check className="size-3.5" /> : i + 1}
            </span>
            <span
              className={cn(
                "ml-2 text-[13px]",
                done && "text-muted",
                active && !failed && "font-medium text-fg",
                active && failed && "font-medium text-red-400",
                !done && !active && "text-faint",
              )}
            >
              {step}
              {active && !failed && <span className="ml-1 inline-block animate-pulse text-accent">▌</span>}
            </span>
            {i < steps.length - 1 && <span className="mx-3 h-px w-6 bg-line" aria-hidden />}
          </li>
        );
      })}
    </ol>
  );
}
