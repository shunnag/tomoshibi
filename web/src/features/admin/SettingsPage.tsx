// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMemo, useState, type SubmitEvent } from "react";
import { ApiError } from "../../api";
import { Alert, errorMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import { AdminPage } from "./AdminParts";
import { useAdminSettings, usePatchSettings, useSmtpTest, type SettingView } from "./hooks";
import styles from "./admin.module.css";

type Value = boolean | number | string;

/** Japanese and English titles of the settings people change most. */
const titles: Record<string, [string, string]> = {
  "instance.name": ["サーバーの名前", "Instance name"],
  "instance.timezone": ["タイムゾーン", "Time zone"],
  "instance.default_locale": ["既定の表示言語", "Default language"],
  "auth.signup": ["アカウント登録", "Sign-up"],
  "auth.password_min": ["パスワードの最低文字数", "Minimum password length"],
  "quota.max_ch": ["1 人あたりのチャネル数", "Channels per user"],
  "quota.max_bd": ["1 人あたりのボード数", "Boards per user"],
  "quota.max_charts": ["1 ボードあたりのグラフ数", "Charts per board"],
  "quota.max_ntf": ["1 人あたりの通知先の数", "Notification targets per user"],
  "public.boards": ["公開ボードを使う", "Public boards"],
  "public.gallery": ["公開ボードの一覧を表示する", "Public board gallery"],
  "public.require_login": ["閲覧にもログインを求める", "Require login to view"],
  "smtp.host": ["メールサーバー", "SMTP server"],
  "smtp.port": ["ポート番号", "SMTP port"],
  "smtp.user": ["ユーザー名", "SMTP user"],
  "smtp.password": ["パスワード", "SMTP password"],
  "smtp.from": ["送信元アドレス", "Sender address"],
  "smtp.tls": ["暗号化", "Transport security"],
  "ingest.daily_cap": ["1 日に受け付けるデータ数", "Daily cap per channel"],
  "ingest.min_interval_ms": ["送信間隔の下限（ミリ秒）", "Minimum send interval (ms)"],
  "retention.days": ["データの保存日数", "Retention (days)"],
  "backup.schedule": ["自動バックアップ", "Automatic backups"],
  "map.tiles": ["地図のタイル", "Map tiles"],
};

const groupOrder = [
  "instance",
  "auth",
  "smtp",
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
  const [locale] = useLocale();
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
  const title = (s: SettingView) => {
    const tt = titles[s.key];
    return tt ? (locale === "en" ? tt[1] : tt[0]) : s.key;
  };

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
          <legend>{g}</legend>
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
                {s.secret && s.stored && !(s.key in draft) && (
                  <span className="muted">{t.admin.secretStored}</span>
                )}
                {s.secret && s.stored && (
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
                  {s.doc} {fmt(t.admin.settingDefault, { value: String(s.default) })}
                </span>
                {err && (
                  <span className="error-text">
                    {err.code === "needs_smtp"
                      ? t.admin.needsSmtp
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
                <code>{s.key}</code>
              </dt>
              <dd>
                {String(s.value) === "" ? (
                  <span className="muted">{t.admin.unset}</span>
                ) : (
                  String(s.value)
                )}
                {s.doc && <div className="muted">{s.doc}</div>}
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
  const common = { id, "aria-invalid": invalid ? (true as const) : undefined };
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
            {v}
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
