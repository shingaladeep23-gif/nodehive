import { type ReactNode, useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import { cn } from "../cn";
import { Button } from "./Button";

export function Modal({
  open,
  onClose,
  title,
  children,
  className,
}: {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  }, [open]);

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      onClick={(e) => {
        if (e.target === ref.current) onClose();
      }}
      className={cn(
        "m-auto w-full max-w-md rounded-xl border border-line bg-panel text-fg shadow-2xl",
        "backdrop:bg-black/60 backdrop:backdrop-blur-sm",
        className,
      )}
    >
      <div className="flex items-center justify-between border-b border-line px-5 py-3.5">
        <h3 className="font-mono text-sm font-semibold">{title}</h3>
        <button
          type="button"
          onClick={onClose}
          aria-label="Close dialog"
          className="cursor-pointer rounded-md p-1 text-muted transition-colors hover:bg-panel-2 hover:text-fg"
        >
          <X className="size-4" />
        </button>
      </div>
      <div className="px-5 py-4">{children}</div>
    </dialog>
  );
}

/** Destructive-action modal requiring the user to type the resource name (PM security UX). */
export function TypedConfirmModal({
  open,
  onClose,
  onConfirm,
  title,
  expected,
  description,
  confirmLabel = "Delete",
  busy,
}: {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void;
  title: ReactNode;
  expected: string;
  description?: ReactNode;
  confirmLabel?: string;
  busy?: boolean;
}) {
  const [value, setValue] = useState("");

  useEffect(() => {
    if (!open) setValue("");
  }, [open]);

  return (
    <Modal open={open} onClose={onClose} title={title}>
      {description && <div className="mb-3 text-[13px] text-muted">{description}</div>}
      <label className="mb-1.5 block text-[13px] text-muted">
        Type <span className="font-mono text-fg">{expected}</span> to confirm
      </label>
      <input
        value={value}
        onChange={(e) => setValue(e.target.value)}
        autoComplete="off"
        spellCheck={false}
        className="mb-4 w-full rounded-lg border border-line bg-bg px-3 py-2 font-mono text-sm text-fg placeholder:text-faint focus:border-danger focus:outline-none"
        placeholder={expected}
      />
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" disabled={value !== expected} loading={busy} onClick={onConfirm}>
          {confirmLabel}
        </Button>
      </div>
    </Modal>
  );
}
