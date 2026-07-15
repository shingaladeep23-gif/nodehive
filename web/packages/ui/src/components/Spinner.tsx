import { cn } from "../cn";

export function Spinner({ className, label }: { className?: string; label?: string }) {
  return (
    <div className={cn("flex items-center justify-center gap-3 text-muted", className)} role="status">
      <span className="size-5 animate-spin rounded-full border-2 border-line border-t-accent" aria-hidden />
      {label && <span className="font-mono text-[13px]">{label}</span>}
    </div>
  );
}
