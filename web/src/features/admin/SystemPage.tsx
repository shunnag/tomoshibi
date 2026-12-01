// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Link } from "react-router";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import { AdminPage } from "./AdminParts";
import { formatBytes, useSystem } from "./hooks";
import styles from "./admin.module.css";

function uptime(seconds: number, t: ReturnType<typeof useT>): string {
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  return fmt(t.admin.uptimeValue, { d, h, m });
}

/** SystemPage shows the version, the database and the data directory. */
export function SystemPage() {
  const t = useT();
  const [locale] = useLocale();
  useDocumentTitle(t.admin.systemTitle);
  const sys = useSystem();
  const num = new Intl.NumberFormat(locale);
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });
  const s = sys.data;
  return (
    <AdminPage title={t.admin.systemTitle} lead={t.admin.systemLead}>
      {sys.isPending && <Loading />}
      {sys.isError && <Alert>{errorMessage(t, sys.error)}</Alert>}
      {s?.publicUrlWarning && <Alert>{t.admin.publicUrlWarning}</Alert>}
      {/* --- last-data --- */}
      {s?.backupWarnings?.includes("insufficient_space") && (
        <Alert>{t.admin.backupWarnInsufficientSpace}</Alert>
      )}
      {s?.backupWarnings?.includes("future_backup") && (
        <Alert>{t.admin.backupWarnFutureBackup}</Alert>
      )}
      {s?.retentionWarnings?.includes("clock_hold") && (
        <Alert>{t.admin.retentionWarnClockHold}</Alert>
      )}
      {s?.retentionWarnings?.includes("backup_hold") && (
        <Alert>{t.admin.retentionWarnBackupHold}</Alert>
      )}
      {s?.retentionWarnings?.includes("no_backup_space") && (
        <Alert>{t.admin.retentionWarnNoBackupSpace}</Alert>
      )}
      {s?.retentionWarnings?.includes("cutoff_limited") && (
        <Alert>{t.admin.retentionWarnCutoffLimited}</Alert>
      )}
      {/* --- end last-data --- */}
      {s && (
        <dl className={styles.facts}>
          <dt>{t.admin.sysVersion}</dt>
          <dd>
            {s.version} <span className="muted">({s.goVersion})</span>
          </dd>
          <dt>{t.admin.sysUptime}</dt>
          <dd>
            {uptime(s.uptimeSeconds ?? 0, t)}
            {s.started && <span className="muted"> ({dateFmt.format(new Date(s.started))})</span>}
          </dd>
          <dt>{t.admin.sysCounts}</dt>
          <dd>
            {fmt(t.admin.sysCountsValue, {
              users: num.format(s.users ?? 0),
              channels: num.format(s.channels ?? 0),
              boards: num.format(s.boards ?? 0),
              points: num.format(s.points ?? 0),
            })}
          </dd>
          <dt>{t.admin.sysDatabase}</dt>
          <dd>
            {formatBytes(s.databaseBytes ?? 0, locale)}{" "}
            <span className="muted">{fmt(t.admin.sysSchema, { n: s.schema })}</span>
          </dd>
          <dt>{t.admin.sysDataDir}</dt>
          <dd>
            <code>{s.dataDir}</code>
            <div>
              {fmt(t.admin.sysDataDirUse, {
                used: formatBytes(s.dataDirBytes ?? 0, locale),
                free: s.freeBytes === undefined ? "-" : formatBytes(s.freeBytes, locale),
              })}
            </div>
          </dd>
          <dt>{t.admin.sysLastBackup}</dt>
          <dd>
            {s.lastBackup ? (
              dateFmt.format(new Date(s.lastBackup))
            ) : (
              <span className="muted">{t.admin.never}</span>
            )}{" "}
            <Link to="/admin/backups">{t.admin.backupsTitle}</Link>
          </dd>
        </dl>
      )}
    </AdminPage>
  );
}
