// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useId, useRef, type ReactNode } from "react";
import { formStyles } from "./forms";
import styles from "./ConfirmDialog.module.css";

/**
 * ConfirmDialog asks before an action that cannot be undone. It is a modal
 * <dialog>: focus moves into it (to the cancel button) and Escape closes it.
 */
export function ConfirmDialog({
  title,
  children,
  confirmLabel,
  cancelLabel,
  busy = false,
  error,
  danger = true,
  focusCancel = true,
  onConfirm,
  onClose,
}: {
  title: string;
  children: ReactNode;
  confirmLabel: string;
  cancelLabel: string;
  busy?: boolean;
  error?: string | undefined;
  danger?: boolean;
  /** false: the first control of the content gets the focus (a form) */
  focusCancel?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const titleId = useId();
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) {
      d.showModal();
      if (focusCancel) {
        cancel.current?.focus();
      }
    }
  }, [focusCancel]);
  return (
    <dialog ref={ref} aria-labelledby={titleId} onClose={onClose} className={styles.dialog}>
      <h2 id={titleId} className={styles.title}>
        {title}
      </h2>
      <div className={styles.body}>{children}</div>
      {error && (
        <p role="alert" className="error-text">
          {error}
        </p>
      )}
      <div className={formStyles.actions}>
        <button
          type="button"
          className={danger ? styles.danger : "primary"}
          disabled={busy}
          onClick={onConfirm}
        >
          {confirmLabel}
        </button>
        <button type="button" ref={cancel} onClick={onClose}>
          {cancelLabel}
        </button>
      </div>
    </dialog>
  );
}
