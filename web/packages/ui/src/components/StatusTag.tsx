import { cn } from "../cn";

export type StatusState = "live" | "ok" | "warn" | "danger" | "idle";

export interface StatusTagProps {
  state: StatusState;
  children: React.ReactNode;
  className?: string;
}

const dotColor: Record<StatusState, string> = {
  live: "bg-amber",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
  idle: "bg-faint",
};

const textColor: Record<StatusState, string> = {
  live: "text-amber-ink",
  ok: "text-ok",
  warn: "text-warn",
  danger: "text-danger",
  idle: "text-muted",
};

// Dot + label. The "live" dot softly pulses (real state only, per anti-slop).
export function StatusTag({ state, children, className }: StatusTagProps) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-2 text-small font-medium",
        textColor[state],
        className,
      )}
    >
      <span
        className={cn(
          "size-2 rounded-pill",
          dotColor[state],
          state === "live" && "soft-pulse",
        )}
        aria-hidden="true"
      />
      {children}
    </span>
  );
}
