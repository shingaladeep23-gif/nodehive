import type { HTMLAttributes, TdHTMLAttributes, ThHTMLAttributes } from "react";
import { cn } from "../cn";

/** Cloudscape-style resource table: dense, bordered container, muted mono headers. */
export function Table({ className, ...rest }: HTMLAttributes<HTMLTableElement>) {
  return (
    <div className="overflow-x-auto rounded-xl border border-line bg-panel">
      <table className={cn("w-full border-collapse text-left text-sm", className)} {...rest} />
    </div>
  );
}

export function Th({ className, ...rest }: ThHTMLAttributes<HTMLTableCellElement>) {
  return (
    <th
      className={cn(
        "border-b border-line px-4 py-2.5 font-mono text-[11px] font-medium uppercase tracking-wider text-muted",
        className,
      )}
      {...rest}
    />
  );
}

export function Td({ className, ...rest }: TdHTMLAttributes<HTMLTableCellElement>) {
  return (
    <td
      className={cn("border-b border-line/60 px-4 py-3 align-middle text-fg", className)}
      {...rest}
    />
  );
}

export function Tr({ className, clickable, ...rest }: HTMLAttributes<HTMLTableRowElement> & { clickable?: boolean }) {
  return (
    <tr
      className={cn(
        "transition-colors duration-100 last:[&>td]:border-b-0",
        clickable && "cursor-pointer hover:bg-panel-2",
        className,
      )}
      {...rest}
    />
  );
}
