import { type ReactNode } from "react";
import { Check } from "lucide-react";
import { cn } from "../cn";

export interface Step {
  label: ReactNode;
  description?: ReactNode;
}

export interface StepperProps {
  steps: Step[];
  // Zero-based index of the current (active) step.
  current: number;
  className?: string;
}

// Numbered vertical steps. Completed = amber check, active = amber ring, ahead = faint.
export function Stepper({ steps, current, className }: StepperProps) {
  return (
    <ol className={cn("flex flex-col", className)}>
      {steps.map((step, i) => {
        const done = i < current;
        const active = i === current;
        const last = i === steps.length - 1;
        return (
          <li key={i} className="flex gap-4">
            <div className="flex flex-col items-center">
              <span
                className={cn(
                  "tnum inline-flex size-8 shrink-0 items-center justify-center rounded-pill border text-small font-medium",
                  done && "border-amber bg-amber text-on-amber",
                  active && "border-amber text-amber-ink",
                  !done && !active && "border-line text-faint",
                )}
                aria-current={active ? "step" : undefined}
              >
                {done ? <Check size={16} strokeWidth={2} /> : i + 1}
              </span>
              {!last && (
                <span
                  className={cn(
                    "my-1 w-px flex-1",
                    done ? "bg-amber" : "bg-line",
                  )}
                  aria-hidden="true"
                />
              )}
            </div>
            <div className={cn("pb-6", last && "pb-0")}>
              <div
                className={cn(
                  "text-body font-medium",
                  active || done ? "text-ink" : "text-muted",
                )}
              >
                {step.label}
              </div>
              {step.description && (
                <div className="mt-1 text-small text-muted">
                  {step.description}
                </div>
              )}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
