import type { ReactNode } from "react";
import { cn } from "../cn";

export function EmptyState({
  icon,
  title,
  body,
  action,
  className,
}: {
  icon?: ReactNode;
  title: ReactNode;
  body?: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "nh-grid-bg flex flex-col items-center justify-center rounded-xl border border-dashed border-line px-6 py-14 text-center",
        className,
      )}
    >
      {icon && <div className="mb-3 text-faint [&>svg]:size-8">{icon}</div>}
      <h3 className="font-mono text-sm font-semibold text-fg">{title}</h3>
      {body && <p className="mt-1.5 max-w-sm text-[13px] text-muted">{body}</p>}
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}
