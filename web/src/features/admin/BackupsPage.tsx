// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { isStatus } from "../../api";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import { AdminPage, cx } from "./AdminParts";
import { formatBytes, useBackups, useCreateBackup, useDeleteBackup, useSystem } from "./hooks";
import styles from "./admin.module.css";

/** BackupsPage makes, lists, downloads and deletes snapshots (DESIGN 17.1). */
export function BackupsPage() {
  const t = useT();
  const [locale] = useLocale();
  useDocumentTitle(t.admin.backupsTitle);
  const backups = useBackups();
  const sys = useSystem();
  const create = useCreateBackup();
  const del = useDeleteBackup();
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "medium" });
  return (
    <AdminPage title={t.admin.backupsTitle} lead={t.admin.backupsLead}>
      <div className={styles.toolbar}>
        <button
          type="button"
          className="primary"
          disabled={create.isPending}
          onClick={() => {
            create.mutate();
          }}
        >
          {create.isPending ? t.admin.backupRunning : t.admin.backupNow}
        </button>
        <span role="status" className="muted">
          {create.data ? fmt(t.admin.backupDone, { name: create.data.name }) : ""}
        </span>
      </div>
      {sys.data?.backupDir && (
        <p className="muted">{fmt(t.admin.backupDir, { dir: sys.data.backupDir })}</p>
      )}
      {create.error && (
        <Alert>
          {isStatus(create.error, 409)
            ? t.admin.backupBusy
            : isStatus(create.error, 507) // last-data
              ? t.admin.backupNoSpace
              : errorMessage(t, create.error)}
        </Alert>
      )}
      {del.error && <Alert>{errorMessage(t, del.error)}</Alert>}
      {backups.isPending && <Loading />}
      {backups.isError && <Alert>{errorMessage(t, backups.error)}</Alert>}
      {backups.data?.length === 0 && <p>{t.admin.backupNone}</p>}
      {backups.data && backups.data.length > 0 && (
        <table className={styles.table}>
          <caption className="visually-hidden">{t.admin.backupsTitle}</caption>
          <thead>
            <tr>
              <th scope="col">{t.admin.backupName}</th>
              <th scope="col">{t.admin.backupCreated}</th>
              <th scope="col">{t.admin.backupSize}</th>
              <th scope="col">{t.admin.colActions}</th>
            </tr>
          </thead>
          <tbody>
            {backups.data.map((b) => (
              <tr key={b.name}>
                <th scope="row" data-label={t.admin.backupName}>
                  <code>{b.name}</code>
                </th>
                <td data-label={t.admin.backupCreated}>
                  <time dateTime={b.created}>{dateFmt.format(new Date(b.created))}</time>
                </td>
                <td data-label={t.admin.backupSize}>{formatBytes(b.bytes, locale)}</td>
                <td data-label={t.admin.colActions}>
                  <div className={styles.actions}>
                    <a
                      href={"/api/t1/admin/backups/" + encodeURIComponent(b.name)}
                      download={b.name}
                      aria-label={fmt(t.admin.downloadLabel, { name: b.name })}
                    >
                      {t.admin.download}
                    </a>
                    <button
                      type="button"
                      className={cx("small", styles.danger)}
                      disabled={del.isPending}
                      aria-label={fmt(t.admin.deleteBackupLabel, { name: b.name })}
                      onClick={() => {
                        if (window.confirm(fmt(t.admin.deleteBackupConfirm, { name: b.name }))) {
                          del.mutate(b.name);
                        }
                      }}
                    >
                      {t.admin.delete}
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p className="muted">{t.admin.backupNote}</p>
    </AdminPage>
  );
}
