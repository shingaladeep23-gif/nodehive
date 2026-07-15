import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { cn } from "../cn";

/** Terminal-style block with a copy button — the canonical SSH-command surface. */
export function CodeBlock({
  code,
  label,
  prompt = "$",
  className,
}: {
  code: string;
  label?: string;
  prompt?: string;
  className?: string;
}) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    await navigator.clipboard.writeText(code);
    setCopied(true);
    setTimeout(() => setCopied(false), 1600);
  }

  return (
    <div className={cn("overflow-hidden rounded-lg border border-line bg-[#0d0d14]", className)}>
      {label && (
        <div className="flex items-center gap-1.5 border-b border-line px-3 py-1.5">
          <span className="size-2 rounded-full bg-line-strong" />
          <span className="size-2 rounded-full bg-line-strong" />
          <span className="size-2 rounded-full bg-line-strong" />
          <span className="ml-2 font-mono text-[11px] text-faint">{label}</span>
        </div>
      )}
      <div className="group relative">
        <pre className="overflow-x-auto px-4 py-3 font-mono text-[13px] leading-relaxed text-fg">
          <span className="select-none text-accent">{prompt} </span>
          {code}
        </pre>
        <button
          type="button"
          onClick={copy}
          aria-label="Copy to clipboard"
          className="absolute right-2 top-2 cursor-pointer rounded-md border border-line bg-panel-2 p-1.5 text-muted opacity-0 transition-opacity duration-150 hover:text-fg focus-visible:opacity-100 group-hover:opacity-100"
        >
          {copied ? <Check className="size-3.5 text-green-400" /> : <Copy className="size-3.5" />}
        </button>
      </div>
    </div>
  );
}
