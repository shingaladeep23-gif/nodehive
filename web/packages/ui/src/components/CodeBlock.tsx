import { useState, useCallback } from "react";
import { Copy, Check } from "lucide-react";
import { cn } from "../cn";

export interface CodeBlockProps {
  code: string;
  // Shown as a mono caption above the block (e.g. filename or shell).
  label?: string;
  className?: string;
}

// Mono code surface with a copy button. No external highlighter (CSP + weight).
export function CodeBlock({ code, label, className }: CodeBlockProps) {
  const [copied, setCopied] = useState(false);

  const copy = useCallback(() => {
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard.writeText(code).then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1600);
      });
    }
  }, [code]);

  return (
    <div
      className={cn(
        "group relative rounded-card border border-line bg-panel-2",
        className,
      )}
    >
      {label && (
        <div className="eyebrow border-b border-line px-4 py-2">{label}</div>
      )}
      <button
        type="button"
        onClick={copy}
        aria-label={copied ? "Copied" : "Copy code"}
        className="absolute right-2 top-2 inline-flex size-8 items-center justify-center rounded-control border border-line bg-panel text-muted transition-colors hover:border-line-strong hover:text-ink"
      >
        {copied ? (
          <Check size={15} strokeWidth={1.75} className="text-ok" />
        ) : (
          <Copy size={15} strokeWidth={1.75} />
        )}
      </button>
      <pre className="overflow-x-auto p-4 pr-12">
        <code className="font-mono text-small leading-relaxed text-ink">
          {code}
        </code>
      </pre>
    </div>
  );
}
