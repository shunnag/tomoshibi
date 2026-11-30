// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useMemo, useRef, useState, type SubmitEvent } from "react";
import { ApiError, call, isStatus, type Schemas } from "../../api";
import { postForm } from "../../api/upload";
import { Alert, errorMessage, formStyles } from "../../app/forms";
import { fmt, useLocale, useT } from "../../i18n";
import { channelKeys } from "./hooks";
import styles from "./ImportDialog.module.css";

type Batch = Schemas["ImportBatch"];

function zoneNames(fallback: string): string[] {
  try {
    const all = Intl.supportedValuesOf("timeZone");
    return all.includes(fallback) ? all : [fallback, ...all];
  } catch {
    return [fallback, "UTC"];
  }
}

/**
 * ImportDialog restores data from a CSV file into a channel (DESIGN 14.2):
 * choose a file and the zone of its times, check the preview, import, and
 * undo the import if it was the wrong file. Nothing reaches the channel
 * before "import".
 */
export function ImportDialog({
  channel,
  timezone,
  onClose,
}: {
  channel: { id: number; label: string };
  timezone: string;
  onClose: () => void;
}) {
  const t = useT();
  const [locale] = useLocale();
  const qc = useQueryClient();
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const zones = useMemo(() => zoneNames(timezone), [timezone]);
  const [file, setFile] = useState<File | null>(null);
  const [zone, setZone] = useState(timezone);
  const [names, setNames] = useState(true);
  const [batch, setBatch] = useState<Batch | null>(null);
  const [undone, setUndone] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) {
      d.showModal();
    }
  }, []);
  const dateFmt = new Intl.DateTimeFormat(locale, {
    dateStyle: "short",
    timeStyle: "medium",
    timeZone: zone,
  });

  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: channelKeys.all });
    void qc.invalidateQueries({ queryKey: channelKeys.one(channel.id) });
  };
  const upload = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!file) {
      return;
    }
    void run(async () => {
      const form = new FormData();
      form.append("zone", zone);
      form.append("file", file, file.name);
      setBatch(await postForm<Batch>("/channels/" + String(channel.id) + "/imports", form));
    });
  };
  const commit = () => {
    if (!batch) {
      return;
    }
    void run(async () => {
      setBatch(
        await call("post", "/imports/{id}/commit", {
          path: { id: batch.id },
          body: { fieldNames: names },
        }),
      );
      refresh();
    });
  };
  const discard = async () => {
    if (batch?.state === "preview") {
      try {
        await call("delete", "/imports/{id}", { path: { id: batch.id } });
      } catch {
        // the preview is replaced at the next upload of the same file
      }
    }
  };
  const undo = () => {
    if (!batch) {
      return;
    }
    void run(async () => {
      await call("delete", "/imports/{id}", { path: { id: batch.id } });
      setUndone(true);
      refresh();
    });
  };
  const close = () => {
    void discard().finally(onClose);
  };

  let alert: string | undefined;
  if (error instanceof ApiError && error.status === 400) {
    alert = fmt(t.importDialog.unreadable, {
      detail: error.errors.map((x) => x.message ?? x.code).join(" / ") || (error.detail ?? ""),
    });
  } else if (isStatus(error, 409)) {
    alert = t.importDialog.duplicate;
  } else if (isStatus(error, 413)) {
    alert = t.importDialog.tooLarge;
  } else if (isStatus(error, 507)) {
    alert = t.importDialog.noRoom;
  } else if (error) {
    alert = errorMessage(t, error);
  }

  return (
    <dialog ref={ref} aria-labelledby={titleId} onClose={close} className={styles.dialog}>
      <h2 id={titleId} className={styles.title}>
        {t.importDialog.title}
      </h2>
      <p className="muted">{fmt(t.importDialog.channel, { name: channel.label })}</p>
      {alert && <Alert>{alert}</Alert>}
      {!batch && (
        <form className={formStyles.form} onSubmit={upload} noValidate>
          <p className="muted">{t.importDialog.lead}</p>
          <label className={styles.field}>
            {t.importDialog.file}
            <input
              type="file"
              accept=".csv,text/csv"
              onChange={(e) => {
                setFile(e.target.files?.[0] ?? null);
              }}
            />
          </label>
          <label className={styles.field}>
            {t.importDialog.zone}
            <select
              value={zone}
              onChange={(e) => {
                setZone(e.target.value);
              }}
            >
              {zones.map((z) => (
                <option key={z} value={z}>
                  {z}
                </option>
              ))}
            </select>
            <span className="muted">{t.importDialog.zoneHelp}</span>
          </label>
          <div className={formStyles.actions}>
            <button type="submit" className="primary" disabled={!file || busy}>
              {busy ? t.importDialog.reading : t.importDialog.preview}
            </button>
            <button type="button" onClick={close}>
              {t.exportDialog.cancel}
            </button>
          </div>
        </form>
      )}
      {batch?.state === "preview" && (
        <div className={formStyles.form}>
          <p role="status">
            {fmt(t.importDialog.summary, {
              rows: batch.rows,
              file: batch.filename,
              dialect: batch.dialect ?? "-",
            })}
          </p>
          {/* --- last-data: notes on the file, e.g. rows beyond the retention --- */}
          {(batch.warnings ?? []).map((w, i) => (
            <Alert key={i}>{w}</Alert>
          ))}
          {/* --- end last-data --- */}
          {(batch.errorCount ?? 0) > 0 && (
            <div className="error-text">
              {fmt(t.importDialog.rowErrors, { count: batch.errorCount ?? 0 })}
              <ul>
                {(batch.errors ?? []).map((er, i) => (
                  <li key={i}>
                    {er.line ? fmt(t.importDialog.line, { line: er.line }) + ": " : ""}
                    {er.message}
                  </li>
                ))}
              </ul>
            </div>
          )}
          <div className={styles.scroll}>
            <table className={styles.table}>
              <caption>{t.importDialog.firstRows}</caption>
              <thead>
                <tr>
                  <th scope="col">{fmt(t.importDialog.timeCol, { zone })}</th>
                  {(batch.fields ?? []).map((f, i) => (
                    <th scope="col" key={i}>
                      {f || "d" + String(i + 1)}
                    </th>
                  ))}
                  <th scope="col">{t.importDialog.commentCol}</th>
                </tr>
              </thead>
              <tbody>
                {(batch.preview ?? []).map((p, i) => (
                  <tr key={i}>
                    <td>
                      <time dateTime={p.created}>{dateFmt.format(new Date(p.created))}</time>
                    </td>
                    {(batch.fields ?? []).map((_, j) => (
                      <td key={j}>{p.values["d" + String(j + 1)] ?? ""}</td>
                    ))}
                    <td>{p.comment ?? ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <label className={formStyles.choice}>
            <input
              type="checkbox"
              checked={names}
              onChange={(e) => {
                setNames(e.target.checked);
              }}
            />
            {t.importDialog.useNames}
          </label>
          <p className="muted">{t.importDialog.commitNote}</p>
          <div className={formStyles.actions}>
            <button type="button" className="primary" disabled={busy} onClick={commit}>
              {fmt(t.importDialog.commit, { rows: batch.rows })}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                void discard().then(() => {
                  setBatch(null);
                });
              }}
            >
              {t.importDialog.other}
            </button>
            <button type="button" onClick={close}>
              {t.exportDialog.cancel}
            </button>
          </div>
        </div>
      )}
      {batch?.state === "committed" && !undone && (
        <div className={formStyles.form}>
          <p role="status">
            {fmt(t.importDialog.done, { rows: batch.rows, skipped: batch.skipped ?? 0 })}
          </p>
          <div className={formStyles.actions}>
            <button type="button" className="primary" onClick={onClose}>
              {t.app.close}
            </button>
            <button type="button" disabled={busy} onClick={undo}>
              {t.importDialog.undo}
            </button>
          </div>
        </div>
      )}
      {undone && (
        <div className={formStyles.form}>
          <p role="status">{t.importDialog.undone}</p>
          <div className={formStyles.actions}>
            <button type="button" className="primary" onClick={onClose}>
              {t.app.close}
            </button>
          </div>
        </div>
      )}
    </dialog>
  );
}
