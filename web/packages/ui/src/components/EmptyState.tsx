import { type ReactNode, type ComponentType } from "react";
import { cn } from "../cn";

export interface EmptyStateProps {
  // A lucide icon component (rendered at stroke 1.75).
  icon?: ComponentType<{ size?: number; strokeWidth?: number; className?: string }>;
  title: ReactNode;
  body?: ReactNode;
  action?: ReactNode;
  className?: string;
}

// Centered icon + title + body + optional action. Quiet, generous space.
export function EmptyState({ icon: Icon, title, body, action, className }: EmptyStateProps) {
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center rounded-card border border-line bg-panel px-6 py-16 text-center",
        className,
      )}
    >
      {Icon && (
        <span className="mb-4 inline-flex size-12 items-center justify-center rounded-pill border border-line text-faint">
          <Icon size={22} strokeWidth={1.75} />
        </span>
      )}
      <h3 className="text-h3 font-medium text-ink">{title}</h3>
      {body && <p className="mt-2 max-w-sm text-small text-muted">{body}</p>}
      {action && <div className="mt-6">{action}</div>}
    </div>
  );
}
