import type { ReactNode } from "react";
import { AlertTriangle, CheckCircle2, Info, XCircle } from "lucide-react";
import { cn } from "../cn";

type Tone = "info" | "ok" | "warn" | "danger";

const tones: Record<Tone, { box: string; Icon: typeof Info }> = {
  info: { box: "border-accent/40 bg-accent/10 text-fg", Icon: Info },
  ok: { box: "border-ok/40 bg-ok-dim text-green-200", Icon: CheckCircle2 },
  warn: { box: "border-warn/40 bg-warn-dim text-amber-200", Icon: AlertTriangle },
  danger: { box: "border-danger/40 bg-danger-dim text-red-200", Icon: XCircle },
};

export function Banner({
  tone = "info",
  children,
  className,
}: {
  tone?: Tone;
  children: ReactNode;
  className?: string;
}) {
  const { box, Icon } = tones[tone];
  return (
    <div
      role={tone === "danger" || tone === "warn" ? "alert" : "status"}
      className={cn("flex items-start gap-2.5 rounded-lg border px-4 py-3 text-[13px]", box, className)}
    >
      <Icon className="mt-0.5 size-4 shrink-0" aria-hidden />
      <div>{children}</div>
    </div>
  );
}
