// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMemo, useState, type SubmitEvent } from "react";
import { ApiError } from "../../api";
import { Alert, errorMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { AdminPage } from "./AdminParts";
import { useAdminSettings, usePatchSettings, useSmtpTest, type SettingView } from "./hooks";
import styles from "./admin.module.css";

type Value = boolean | number | string;

/** defaultText words the default value of a setting in the page's language. */
function defaultText(t: Messages, s: SettingView): string {
  const v = s.default;
  if (typeof v === "boolean") {
    return v ? t.settingsText.on : t.settingsText.off;
  }
  if (v === "") {
    return t.settingsText.empty;
  }
  return text(t.settingsText.choice, s.key + "." + String(v)) ?? String(v);
}

/** sourceText words where a value came from (file, environment, flag, ...). */
function sourceText(t: Messages, src: SettingView["source"]): string {
  const name = src?.name ?? "";
  switch (src?.kind) {
    case "file":
      return src.line
        ? fmt(t.admin.source.fileLine, { name, line: src.line })
        : fmt(t.admin.source.file, { name });
    case "env":
      return fmt(t.admin.source.env, { name });
    case "flag":
      return fmt(t.admin.source.flag, { name });
    case "database":
      return t.admin.source.database;
    default:
      return t.admin.source.default;
  }
}

/** text looks up a setting text by its key; undefined when the dictionary has none. */
function text(dict: Readonly<Record<string, string>>, key: string): string | undefined {
  return Object.hasOwn(dict, key) ? dict[key] : undefined;
}

const groupOrder = [
  "instance",
  "auth",
  "smtp",
  "notify",
  "quota",
  "public",
  "ingest",
  "read",
  "retention",
  "backup",
  "map",
  "ui",
];

function groupOf(key: string): string {
  return key.split(".")[0] ?? key;
}

/** SettingsPage edits the runtime settings; start-up values are shown read-only. */
export function SettingsPage() {
  const t = useT();
  useDocumentTitle(t.admin.settingsTitle);
  const settings = useAdminSettings();
  return (
    <AdminPage title={t.admin.settingsTitle} lead={t.admin.settingsLead}>
      {settings.isPending && <Loading />}
      {settings.isError && <Alert>{errorMessage(t, settings.error)}</Alert>}
      {settings.data && <SettingsForm list={settings.data} />}
      <SmtpTest />
    </AdminPage>
  );
}

function SettingsForm({ list }: { list: SettingView[] }) {
  const t = useT();
  const patch = usePatchSettings();
  const [draft, setDraft] = useState<Record<string, Value | null>>({});
  const runtime = useMemo(() => list.filter((s) => s.tier === "runtime"), [list]);
  const bootstrap = useMemo(() => list.filter((s) => s.tier === "bootstrap"), [list]);
  const groups = useMemo(() => {
    const m = new Map<string, SettingView[]>();
    for (const s of runtime) {
      const g = groupOf(s.key);
      m.set(g, [...(m.get(g) ?? []), s]);
    }
    const rank = (g: string) => {
      const i = groupOrder.indexOf(g);
      return i < 0 ? groupOrder.length : i;
    };
    return [...m.entries()].sort((a, b) => rank(a[0]) - rank(b[0]) || a[0].localeCompare(b[0]));
  }, [runtime]);
  const fieldErrors = patch.error instanceof ApiError ? patch.error.errors : [];
  const errorOf = (key: string) => fieldErrors.find((e) => e.field === key);
  const changed = Object.keys(draft).length;
  // Titles and help come from the dictionaries; a key the web does not
  // know yet shows its key and the server's (English) description.
  const title = (s: SettingView) => text(t.settingsText.title, s.key) ?? s.key;
  const help = (s: SettingView) => text(t.settingsText.help, s.key) ?? s.doc;

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (changed === 0) {
      return;
    }
    patch.mutate(draft, {
      onSuccess: () => {
        setDraft({});
      },
    });
  };
  const set = (key: string, v: Value | null) => {
    patch.reset();
    setDraft((d) => ({ ...d, [key]: v }));
  };

  return (
    <form className={styles.page} onSubmit={submit} noValidate>
      {patch.error && fieldErrors.length === 0 && <Alert>{errorMessage(t, patch.error)}</Alert>}
      {fieldErrors.length > 0 && <Alert>{t.admin.settingsInvalid}</Alert>}
      {groups.map(([g, items]) => (
        <fieldset key={g} className={styles.group}>
          <legend>{text(t.settingsText.group, g) ?? g}</legend>
          {items.map((s) => {
            const err = errorOf(s.key);
            const value = s.key in draft ? draft[s.key] : s.value;
            const id = "setting-" + s.key.replace(/\W/g, "-");
            return (
              <div key={s.key} className={styles.setting}>
                <label htmlFor={id}>
                  {title(s)} {title(s) !== s.key && <code>{s.key}</code>}
                </label>
                <SettingInput
                  id={id}
                  s={s}
                  value={value ?? null}
                  invalid={err !== undefined}
                  onChange={(v) => {
                    set(s.key, v);
                  }}
                />
                {s.pinned && (
                  <span className="muted" data-testid={"pinned-" + s.key}>
                    {fmt(t.admin.pinnedNote, { source: sourceText(t, s.source) })}
                  </span>
                )}
                {s.secret && s.stored && !s.pinned && !(s.key in draft) && (
                  <span className="muted">{t.admin.secretStored}</span>
                )}
                {s.secret && s.stored && !s.pinned && (
                  <button
                    type="button"
                    className="small"
                    onClick={() => {
                      set(s.key, null);
                    }}
                  >
                    {t.admin.secretClear}
                  </button>
                )}
                <span className="muted">
                  {help(s)} {fmt(t.admin.settingDefault, { value: defaultText(t, s) })}
                </span>
                {err && (
                  <span className="error-text">
                    {err.code === "needs_smtp"
                      ? t.admin.needsSmtp
                      : err.code === "outside_data_dir"
                        ? t.admin.backupDirOutside
                        : (err.message ?? t.errors.invalid)}
                  </span>
                )}
              </div>
            );
          })}
        </fieldset>
      ))}
      <div className={formStyles.actions}>
        <button type="submit" className="primary" disabled={patch.isPending || changed === 0}>
          {patch.isPending ? t.account.saving : fmt(t.admin.saveSettings, { count: changed })}
        </button>
        {changed > 0 && (
          <button
            type="button"
            onClick={() => {
              setDraft({});
              patch.reset();
            }}
          >
            {t.admin.discard}
          </button>
        )}
        <span role="status" className="muted">
          {patch.isSuccess ? t.admin.settingsSaved : ""}
        </span>
      </div>
      <fieldset className={styles.group}>
        <legend>{t.admin.bootstrapTitle}</legend>
        <p className="muted">{t.admin.bootstrapLead}</p>
        <dl className={styles.facts}>
          {bootstrap.map((s) => (
            <div key={s.key} className={styles.factRow}>
              <dt>
                {title(s)} <code>{s.key}</code>
              </dt>
              <dd>
                {String(s.value) === "" ? (
                  <span className="muted">{t.admin.unset}</span>
                ) : (
                  String(s.value)
                )}
                {help(s) && <div className="muted">{help(s)}</div>}
                <div className="muted">
                  {fmt(t.admin.sourceLabel, { source: sourceText(t, s.source) })}
                </div>
              </dd>
            </div>
          ))}
        </dl>
      </fieldset>
    </form>
  );
}

function SettingInput({
  id,
  s,
  value,
  invalid,
  onChange,
}: {
  id: string;
  s: SettingView;
  value: Value | null;
  invalid: boolean;
  onChange: (v: Value | null) => void;
}) {
  const t = useT();
  const common = {
    id,
    "aria-invalid": invalid ? (true as const) : undefined,
    disabled: s.pinned,
  };
  if (s.kind === "bool") {
    return (
      <input
        {...common}
        type="checkbox"
        checked={value === true}
        onChange={(e) => {
          onChange(e.target.checked);
        }}
      />
    );
  }
  if (s.kind === "enum") {
    return (
      <select
        {...common}
        value={String(value ?? s.default)}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      >
        {(s.enum ?? []).map((v) => (
          <option key={v} value={v}>
            {text(t.settingsText.choice, s.key + "." + v) ?? v}
          </option>
        ))}
      </select>
    );
  }
  if (s.kind === "int") {
    return (
      <input
        {...common}
        type="number"
        inputMode="numeric"
        min={s.min}
        max={s.max}
        value={value === null ? "" : String(value)}
        onChange={(e) => {
          const v = e.target.value.trim();
          onChange(v === "" ? null : Number(v));
        }}
      />
    );
  }
  return (
    <input
      {...common}
      type={s.secret ? "password" : "text"}
      autoComplete={s.secret ? "new-password" : "off"}
      spellCheck={false}
      value={value === null ? "" : String(value)}
      onChange={(e) => {
        onChange(e.target.value);
      }}
    />
  );
}

function SmtpTest() {
  const t = useT();
  const test = useSmtpTest();
  const [to, setTo] = useState("");
  return (
    <section className={styles.group} aria-labelledby="smtp-test">
      <h2 id="smtp-test">{t.admin.smtpTestTitle}</h2>
      <p className="muted">{t.admin.smtpTestLead}</p>
      <form
        className={styles.inline}
        onSubmit={(e) => {
          e.preventDefault();
          test.mutate(to.trim());
        }}
        noValidate
      >
        <label className={styles.setting}>
          {t.admin.smtpTestTo}
          <input
            type="email"
            value={to}
            onChange={(e) => {
              setTo(e.target.value);
            }}
          />
        </label>
        <button type="submit" disabled={test.isPending}>
          {t.admin.smtpTestSend}
        </button>
      </form>
      <p role="status" className={test.data && !test.data.ok ? "error-text" : "muted"}>
        {test.data
          ? test.data.ok
            ? t.admin.smtpTestOk
            : fmt(t.admin.smtpTestFailed, { detail: test.data.detail ?? "" })
          : ""}
        {test.error ? errorMessage(t, test.error) : ""}
      </p>
    </section>
  );
}
