import { type ReactNode, useState } from "react";
import { Button, Field, Input, Modal } from "@nodehive/ui";

// Type-to-confirm destructive modal. The DS has no such primitive, so this is
// composed from Modal + Field + Input. Confirm stays disabled until the typed
// value exactly matches `expected`.
export function TypedConfirmModal({
  open,
  onClose,
  onConfirm,
  busy,
  title,
  expected,
  confirmLabel = "Delete",
  description,
}: {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void;
  busy: boolean;
  title: string;
  expected: string;
  confirmLabel?: string;
  description: ReactNode;
}) {
  const [typed, setTyped] = useState("");
  const match = typed === expected;
  return (
    <Modal
      open={open}
      onClose={onClose}
      title={title}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" loading={busy} disabled={!match} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-small text-muted">{description}</p>
        <Field
          label={
            <>
              Type <span className="font-mono text-ink">{expected}</span> to confirm
            </>
          }
          htmlFor="typed-confirm"
        >
          <Input
            id="typed-confirm"
            className="font-mono"
            autoComplete="off"
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
          />
        </Field>
      </div>
    </Modal>
  );
}
