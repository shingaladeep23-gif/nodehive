import type { ReactNode } from "react";

/**
 * Page masthead. `eyebrow` is a small-caps mono kicker; the title is
 * display-weight, hierarchy from scale + tight tracking (not bold). Actions
 * sit inline on the right and wrap on narrow screens.
 */
export function PageHeader({
  title,
  subtitle,
  eyebrow,
  actions,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  eyebrow?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <div className="mb-10 flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        {eyebrow && <div className="eyebrow mb-3">{eyebrow}</div>}
        <h1 className="text-h1 font-medium tracking-[-0.02em] text-ink">{title}</h1>
        {subtitle && (
          <p className="mt-2 max-w-2xl text-small leading-relaxed text-muted">{subtitle}</p>
        )}
      </div>
      {actions && <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}
