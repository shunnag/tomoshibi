// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useId, useRef, type ReactNode } from "react";
import styles from "./ui.module.css";

/**
 * Modal is a modal <dialog> with a heading: focus moves into it, Escape
 * and the cancel buttons of its content close it (onClose).
 */
export function Modal({
  title,
  onClose,
  children,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) {
      d.showModal();
    }
  }, []);
  return (
    <dialog ref={ref} aria-labelledby={titleId} onClose={onClose} className={styles.dialog}>
      <h2 id={titleId} className={styles.dialogTitle}>
        {title}
      </h2>
      {children}
    </dialog>
  );
}
