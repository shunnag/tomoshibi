// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useId, useRef, useState, type SubmitEvent } from "react";
import { formStyles } from "../../app/forms";
import { fmt, useT } from "../../i18n";
import { exportUrl, today, type ExportChoice } from "./exportUrl";
import styles from "./ExportDialog.module.css";

/**
 * ExportDialog asks for the period and the time format of a CSV download
 * (SPEC 4.8) and starts it. It is a modal <dialog>: focus moves into it and
 * Escape closes it. The spreadsheet-safe form is the default: comments come
 * from devices and imports, and a download started here usually ends in a
 * spreadsheet (the API's default stays the raw form for round trips).
 */
export function ExportDialog({
  channel,
  timezone,
  onClose,
}: {
  channel: { id: number; label: string };
  timezone: string;
  onClose: () => void;
}) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const safeHintId = useId();
  const [c, setC] = useState<ExportChoice>(() => ({
    all: false,
    start: today(),
    end: today(),
    time: "local",
    hideColumn: false,
    spreadsheetSafe: true,
  }));
  const [problem, setProblem] = useState("");
  useEffect(() => {
    // Removing the element on unmount also leaves the modal state, so no
    // cleanup is needed (and a close() here would report a close to the
    // parent in development's double-run of effects).
    const d = ref.current;
    if (d && !d.open) {
      d.showModal();
    }
  }, []);

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!c.all) {
      if (!c.start || !c.end) {
        setProblem(t.exportDialog.missingDate);
        return;
      }
      if (c.start > c.end) {
        setProblem(t.exportDialog.invalidRange);
        return;
      }
    }
    const a = document.createElement("a");
    a.href = exportUrl(channel.id, c);
    a.download = "data" + String(channel.id) + ".csv";
    a.rel = "noopener";
    document.body.appendChild(a);
    a.click();
    a.remove();
    onClose();
  };

  return (
    <dialog ref={ref} aria-labelledby={titleId} onClose={onClose} className={styles.dialog}>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        <h2 id={titleId} className={styles.title}>
          {t.exportDialog.title}
        </h2>
        <p className="muted">{fmt(t.exportDialog.channel, { name: channel.label })}</p>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.exportDialog.range}</legend>
          <label className={formStyles.choice}>
            <input
              type="radio"
              name="range"
              checked={!c.all}
              onChange={() => {
                setC({ ...c, all: false });
              }}
            />
            {t.exportDialog.rangeDates}
          </label>
          <div className={styles.dates}>
            <label>
              {t.exportDialog.start}
              <input
                type="date"
                name="start"
                value={c.start}
                disabled={c.all}
                onChange={(e) => {
                  setC({ ...c, start: e.target.value });
                }}
              />
            </label>
            <label>
              {t.exportDialog.end}
              <input
                type="date"
                name="end"
                value={c.end}
                disabled={c.all}
                onChange={(e) => {
                  setC({ ...c, end: e.target.value });
                }}
              />
            </label>
          </div>
          <label className={formStyles.choice}>
            <input
              type="radio"
              name="range"
              checked={c.all}
              onChange={() => {
                setC({ ...c, all: true });
              }}
            />
            {t.exportDialog.rangeAll}
          </label>
        </fieldset>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.exportDialog.time}</legend>
          {(["local", "utc"] as const).map((v) => (
            <label key={v} className={formStyles.choice}>
              <input
                type="radio"
                name="time"
                checked={c.time === v}
                onChange={() => {
                  setC({ ...c, time: v });
                }}
              />
              {v === "local"
                ? fmt(t.exportDialog.timeLocal, { zone: timezone })
                : t.exportDialog.timeUtc}
            </label>
          ))}
        </fieldset>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.exportDialog.options}</legend>
          <label className={formStyles.choice}>
            <input
              type="checkbox"
              checked={c.hideColumn}
              onChange={(e) => {
                setC({ ...c, hideColumn: e.target.checked });
              }}
            />
            {t.exportDialog.hideColumn}
          </label>
          <label className={formStyles.choice}>
            <input
              type="checkbox"
              checked={c.spreadsheetSafe}
              aria-describedby={safeHintId}
              onChange={(e) => {
                setC({ ...c, spreadsheetSafe: e.target.checked });
              }}
            />
            {t.exportDialog.spreadsheetSafe}
          </label>
          <p id={safeHintId} className={formStyles.help}>
            {t.exportDialog.spreadsheetSafeHint}
          </p>
        </fieldset>
        {problem && (
          <p role="alert" className="error-text">
            {problem}
          </p>
        )}
        <div className={formStyles.actions}>
          <button type="submit" className="primary">
            {t.exportDialog.download}
          </button>
          <button type="button" onClick={onClose}>
            {t.exportDialog.cancel}
          </button>
        </div>
      </form>
    </dialog>
  );
}
