// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { NavLink } from "react-router";
import { Alert } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useT } from "../../i18n";
import { RequireAuth } from "../auth/RequireAuth";
import { useSession } from "../auth/hooks";
import { copyText } from "../channels/clipboard";
import styles from "./admin.module.css";

/** cx joins class names, skipping undefined ones. */
export function cx(...names: (string | undefined | false)[]): string {
  return names.filter(Boolean).join(" ");
}

/** RequireAdmin shows its children to administrators only. */
export function RequireAdmin({ children }: { children: ReactNode }) {
  return (
    <RequireAuth>
      <AdminOnly>{children}</AdminOnly>
    </RequireAuth>
  );
}

function AdminOnly({ children }: { children: ReactNode }) {
  const t = useT();
  const session = useSession();
  if (session.isPending) {
    return <Loading />;
  }
  if (session.data?.kind !== "full" || session.data.user?.role !== "admin") {
    return <Alert>{t.admin.forbidden}</Alert>;
  }
  return children;
}

/** AdminPage is the frame of an administration page with its sub-menu. */
export function AdminPage({
  title,
  lead,
  children,
}: {
  title: string;
  lead?: string;
  children: ReactNode;
}) {
  const t = useT();
  return (
    <section className={styles.page}>
      <nav aria-label={t.admin.navLabel} className={styles.subnav}>
        <NavLink to="/admin/users">{t.admin.usersTitle}</NavLink>
        <NavLink to="/admin/settings">{t.admin.settingsTitle}</NavLink>
        <NavLink to="/admin/import">{t.admin.importTitle}</NavLink>
        <NavLink to="/admin/system">{t.admin.systemTitle}</NavLink>
        <NavLink to="/admin/backups">{t.admin.backupsTitle}</NavLink>
      </nav>
      <h1>{title}</h1>
      {lead && <p className="muted">{lead}</p>}
      {children}
    </section>
  );
}

/**
 * Modal is a modal <dialog> with a heading: focus moves into it and
 * Escape closes it.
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

/** LinkBox shows a link to hand over, with a copy button. */
export function LinkBox({ label, url }: { label: string; url: string }) {
  const t = useT();
  const [status, setStatus] = useState<"" | "copied" | "failed">("");
  return (
    <div className={styles.linkBox}>
      <label>
        {label}
        <input
          readOnly
          value={url}
          onFocus={(e) => {
            e.target.select();
          }}
        />
      </label>
      <button
        type="button"
        className="small"
        onClick={() => {
          void copyText(url).then((ok) => {
            setStatus(ok ? "copied" : "failed");
          });
        }}
      >
        {t.keys.copy}
      </button>
      <span
        role="status"
        aria-live="polite"
        className={status === "failed" ? "error-text" : "muted"}
      >
        {status === "copied" ? t.keys.copied : status === "failed" ? t.admin.copyFailed : ""}
      </span>
    </div>
  );
}
