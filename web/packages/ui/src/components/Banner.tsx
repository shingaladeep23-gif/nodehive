import { type ReactNode } from "react";
import { Info, TriangleAlert, OctagonAlert, CircleCheck, X } from "lucide-react";
import { cn } from "../cn";

type Tone = "info" | "warn" | "danger" | "ok";

export interface BannerProps {
  tone?: Tone;
  title?: ReactNode;
  children?: ReactNode;
  onDismiss?: () => void;
  className?: string;
}

const config: Record<Tone, { cls: string; icon: typeof Info }> = {
  info: { cls: "bg-panel-2 text-ink border-line", icon: Info },
  ok: { cls: "bg-ok-dim text-ink border-line", icon: CircleCheck },
  warn: { cls: "bg-warn-dim text-ink border-line", icon: TriangleAlert },
  danger: { cls: "bg-danger-dim text-ink border-line", icon: OctagonAlert },
};

const iconColor: Record<Tone, string> = {
  info: "text-muted",
  ok: "text-ok",
  warn: "text-warn",
  danger: "text-danger",
};

// Inline contextual message. Icon color carries the tone; body stays ink.
export function Banner({ tone = "info", title, children, onDismiss, className }: BannerProps) {
  const { cls, icon: Icon } = config[tone];
  return (
    <div
      role="status"
      className={cn(
        "flex items-start gap-3 rounded-card border p-4 text-small",
        cls,
        className,
      )}
    >
      <Icon
        size={18}
        strokeWidth={1.75}
        className={cn("mt-0.5 shrink-0", iconColor[tone])}
        aria-hidden="true"
      />
      <div className="min-w-0 flex-1">
        {title && <div className="font-medium text-ink">{title}</div>}
        {children && <div className="text-muted">{children}</div>}
      </div>
      {onDismiss && (
        <button
          type="button"
          onClick={onDismiss}
          aria-label="Dismiss"
          className="shrink-0 rounded-control p-1 text-faint transition-colors hover:text-ink"
        >
          <X size={16} strokeWidth={1.75} />
        </button>
      )}
    </div>
  );
}
