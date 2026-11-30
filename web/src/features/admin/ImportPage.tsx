// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState, type SubmitEvent } from "react";
import { ApiError } from "../../api";
import { Alert, Field, errorMessage, formStyles } from "../../app/forms";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import { AdminPage } from "./AdminParts";
import { useImportChannels, type ImportReport } from "./hooks";
import styles from "./admin.module.css";

const emptyFields = ["", "", "", "", "", "", "", ""];

/**
 * ImportPage brings existing channels in with their ids and keys (SPEC
 * 2.11, C-34): one channel through the form, or many through a manifest
 * file (CSV or JSON, the format of "tomoshibi channel import").
 */
export function ImportPage() {
  const t = useT();
  useDocumentTitle(t.admin.importTitle);
  const imp = useImportChannels();
  return (
    <AdminPage title={t.admin.importTitle} lead={t.admin.importLead}>
      <SingleChannel run={imp} />
      <ManifestFile run={imp} />
      {imp.error && <Alert>{importError(t, imp.error)}</Alert>}
      {imp.data && <Report report={imp.data} />}
    </AdminPage>
  );
}

type Run = ReturnType<typeof useImportChannels>;

function importError(t: ReturnType<typeof useT>, err: unknown): string {
  if (err instanceof ApiError && err.status === 413) {
    return t.admin.importFileTooLarge;
  }
  if (err instanceof ApiError && err.errors.length > 0) {
    return err.errors.map((e) => e.message ?? e.code).join(" / ");
  }
  return errorMessage(t, err);
}

function SingleChannel({ run }: { run: Run }) {
  const t = useT();
  const [f, setF] = useState({
    id: "",
    owner: "",
    writeKey: "",
    readKey: "",
    name: "",
    deviceKeys: "",
    userKey: "",
  });
  const [fields, setFields] = useState<string[]>(emptyFields);
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => {
    setF({ ...f, [k]: e.target.value });
  };
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    const named = fields.map((x) => x.trim());
    while (named.length > 0 && named[named.length - 1] === "") {
      named.pop();
    }
    run.mutate({
      channels: [
        {
          id: Number(f.id),
          owner: f.owner.trim(),
          writeKey: f.writeKey.trim(),
          ...(f.readKey.trim() ? { readKey: f.readKey.trim() } : {}),
          ...(f.name.trim() ? { name: f.name.trim() } : {}),
          ...(named.length > 0 ? { fields: named } : {}),
          ...(f.deviceKeys.trim()
            ? { deviceKeys: f.deviceKeys.split(/[\s,]+/).filter(Boolean) }
            : {}),
          ...(f.userKey.trim() ? { userKey: f.userKey.trim() } : {}),
        },
      ],
    });
  };
  return (
    <form className={styles.group} onSubmit={submit} noValidate aria-labelledby="import-one">
      <h2 id="import-one">{t.admin.importOne}</h2>
      <div className={styles.grid}>
        <Field label={t.admin.importId} help={t.admin.importIdHelp}>
          {(p) => <input {...p} inputMode="numeric" required value={f.id} onChange={set("id")} />}
        </Field>
        <Field label={t.admin.importOwner} help={t.admin.importOwnerHelp}>
          {(p) => <input {...p} type="email" required value={f.owner} onChange={set("owner")} />}
        </Field>
        <Field label={t.admin.importWriteKey}>
          {(p) => (
            <input
              {...p}
              required
              spellCheck={false}
              autoComplete="off"
              value={f.writeKey}
              onChange={set("writeKey")}
            />
          )}
        </Field>
        <Field label={t.admin.importReadKey} help={t.admin.importReadKeyHelp}>
          {(p) => (
            <input
              {...p}
              spellCheck={false}
              autoComplete="off"
              value={f.readKey}
              onChange={set("readKey")}
            />
          )}
        </Field>
        <Field label={t.admin.importName}>
          {(p) => <input {...p} maxLength={80} value={f.name} onChange={set("name")} />}
        </Field>
        <Field label={t.admin.importDeviceKeys} help={t.admin.importDeviceKeysHelp}>
          {(p) => (
            <input {...p} spellCheck={false} value={f.deviceKeys} onChange={set("deviceKeys")} />
          )}
        </Field>
        <Field label={t.admin.importUserKey} help={t.admin.importUserKeyHelp}>
          {(p) => (
            <input
              {...p}
              spellCheck={false}
              autoComplete="off"
              value={f.userKey}
              onChange={set("userKey")}
            />
          )}
        </Field>
      </div>
      <fieldset className={formStyles.fieldset}>
        <legend className={formStyles.legend}>{t.admin.importFields}</legend>
        <div className={styles.grid}>
          {fields.map((v, i) => (
            <label key={i}>
              {"d" + String(i + 1)}
              <input
                maxLength={80}
                value={v}
                onChange={(e) => {
                  const next = [...fields];
                  next[i] = e.target.value;
                  setFields(next);
                }}
              />
            </label>
          ))}
        </div>
      </fieldset>
      <div className={formStyles.actions}>
        <button type="submit" className="primary" disabled={run.isPending}>
          {t.admin.importSubmit}
        </button>
      </div>
    </form>
  );
}

function ManifestFile({ run }: { run: Run }) {
  const t = useT();
  const [text, setText] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [tooLarge, setTooLarge] = useState(false);
  return (
    <form
      className={styles.group}
      aria-labelledby="import-many"
      onSubmit={(e) => {
        e.preventDefault();
        if (text !== null) {
          run.mutate({ manifest: text });
        }
      }}
    >
      <h2 id="import-many">{t.admin.importMany}</h2>
      <p className="muted">{t.admin.importManyLead}</p>
      <label className={styles.setting}>
        {t.admin.importFile}
        <input
          type="file"
          accept=".csv,.json,text/csv,application/json"
          onChange={(e) => {
            const file = e.target.files?.[0];
            setText(null);
            setTooLarge(false);
            if (!file) {
              return;
            }
            // The native API reads JSON bodies up to 64 KiB.
            if (file.size > 60 * 1024) {
              setTooLarge(true);
              return;
            }
            setName(file.name);
            void file.text().then(setText);
          }}
        />
      </label>
      {tooLarge && <Alert>{t.admin.importFileTooLarge}</Alert>}
      <div className={formStyles.actions}>
        <button type="submit" disabled={run.isPending || text === null}>
          {text === null ? t.admin.importSubmit : fmt(t.admin.importFileSubmit, { name })}
        </button>
      </div>
    </form>
  );
}

function Report({ report }: { report: ImportReport }) {
  const t = useT();
  const created = report.items.filter((i) => i.kind === "channel" && i.result === "created").length;
  const rejected = report.items.filter((i) => i.result === "rejected").length;
  return (
    <section aria-labelledby="import-report" className={styles.group}>
      <h2 id="import-report">{t.admin.reportTitle}</h2>
      <p role="status">{fmt(t.admin.reportSummary, { created, rejected })}</p>
      <table className={styles.table}>
        <thead>
          <tr>
            <th scope="col">{t.admin.reportKind}</th>
            <th scope="col">ID</th>
            <th scope="col">{t.admin.reportResult}</th>
            <th scope="col">{t.admin.reportMessage}</th>
          </tr>
        </thead>
        <tbody>
          {report.items.map((it, i) => (
            <tr key={i}>
              <td data-label={t.admin.reportKind}>
                {it.kind === "user" ? t.admin.kindUser : t.admin.kindChannel}
              </td>
              <td data-label="ID">
                <code>{it.id}</code>
              </td>
              <td
                data-label={t.admin.reportResult}
                className={it.result === "rejected" ? "error-text" : undefined}
              >
                {it.result === "created"
                  ? t.admin.resultCreated
                  : it.result === "rejected"
                    ? t.admin.resultRejected
                    : it.result}
              </td>
              <td data-label={t.admin.reportMessage}>
                {it.message}
                {(it.warnings ?? []).map((w, j) => (
                  <div key={j} className="muted">
                    {w}
                  </div>
                ))}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}
