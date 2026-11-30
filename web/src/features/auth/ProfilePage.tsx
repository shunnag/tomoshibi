// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type SubmitEvent } from "react";
import { ApiError, isStatus } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT, type Locale } from "../../i18n";
import { copyText } from "../channels/clipboard";
import {
  useChangePassword,
  useMySessions,
  useRegenerateUserKey,
  useRevokeSession,
  useUpdateProfile,
  userKeyQuery,
} from "./accountHooks";
import { useSession } from "./hooks";
import { PasswordPair } from "./PasswordPair";
import styles from "./ProfilePage.module.css";

/** ProfilePage: name and language, password, user key and sessions (SPEC 4.3). */
export function ProfilePage() {
  const t = useT();
  useDocumentTitle(t.account.profileTitle);
  const session = useSession();
  const user = session.data?.kind === "full" ? session.data.user : null;
  if (!user) {
    return <Loading />;
  }
  return (
    <section className={styles.page}>
      <h1>{t.account.profileTitle}</h1>
      <p className="muted">{fmt(t.account.profileLead, { email: user.email })}</p>
      <ProfileForm name={user.name} locale={user.locale} />
      <PasswordForm />
      <UserKeySection hasKey={user.hasUserKey} />
      <SessionsSection />
    </section>
  );
}

function ProfileForm({
  name: initialName,
  locale: initialLocale,
}: {
  name: string;
  locale: Locale;
}) {
  const t = useT();
  const [, setLocale] = useLocale();
  const update = useUpdateProfile();
  const [name, setName] = useState(initialName);
  const [locale, setLoc] = useState<Locale>(initialLocale);
  const fields = update.error instanceof ApiError ? update.error.fieldCodes() : {};
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    update.mutate(
      { name: name.trim(), locale },
      {
        onSuccess: (me) => {
          setLocale(me.locale);
        },
      },
    );
  };
  return (
    <form className={formStyles.form} onSubmit={submit} noValidate aria-labelledby="profile-name">
      <h2 id="profile-name">{t.account.nameSection}</h2>
      <Field
        label={t.account.name}
        help={t.account.nameHelp}
        error={fieldMessage(t, "name", fields.name)}
      >
        {(p) => (
          <input
            {...p}
            name="name"
            autoComplete="nickname"
            maxLength={32}
            value={name}
            onChange={(e) => {
              setName(e.target.value);
              update.reset();
            }}
          />
        )}
      </Field>
      <Field label={t.account.language}>
        {(p) => (
          <select
            {...p}
            value={locale}
            onChange={(e) => {
              setLoc(e.target.value as Locale);
              update.reset();
            }}
          >
            <option value="ja" lang="ja">
              日本語
            </option>
            <option value="en" lang="en">
              English
            </option>
          </select>
        )}
      </Field>
      {update.isError && !fields.name && <Alert>{errorMessage(t, update.error)}</Alert>}
      <div className={formStyles.actions}>
        <button type="submit" className="primary" disabled={update.isPending}>
          {update.isPending ? t.account.saving : t.account.save}
        </button>
        <span role="status" className="muted">
          {update.isSuccess ? t.account.saved : ""}
        </span>
      </div>
    </form>
  );
}

function PasswordForm() {
  const t = useT();
  const change = useChangePassword();
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const fields = change.error instanceof ApiError ? change.error.fieldCodes() : {};
  let alert: string | undefined;
  if (isStatus(change.error, 403)) {
    alert = t.account.wrongPassword;
  } else if (change.error && !fields.password) {
    alert = errorMessage(t, change.error);
  }
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (password !== confirm) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    change.mutate(
      { current, password },
      {
        onSuccess: () => {
          setCurrent("");
          setPassword("");
          setConfirm("");
        },
      },
    );
  };
  return (
    <form
      className={formStyles.form}
      onSubmit={submit}
      noValidate
      aria-labelledby="profile-password"
    >
      <h2 id="profile-password">{t.account.passwordSection}</h2>
      {alert && <Alert>{alert}</Alert>}
      <Field label={t.account.currentPassword}>
        {(p) => (
          <input
            {...p}
            type="password"
            name="current-password"
            autoComplete="current-password"
            required
            value={current}
            onChange={(e) => {
              setCurrent(e.target.value);
            }}
          />
        )}
      </Field>
      <PasswordPair
        password={password}
        confirm={confirm}
        onPassword={setPassword}
        onConfirm={setConfirm}
        error={fieldMessage(t, "password", fields.password)}
        mismatch={mismatch}
      />
      <div className={formStyles.actions}>
        <button type="submit" className="primary" disabled={change.isPending}>
          {t.account.changePassword}
        </button>
        <span role="status" className="muted">
          {change.isSuccess ? t.account.passwordChanged : ""}
        </span>
      </div>
    </form>
  );
}

/**
 * UserKeySection shows, copies and (re)generates the user key; the profile
 * and the device keys page (devices present it with their device key) use
 * it.
 */
export function UserKeySection({ hasKey }: { hasKey: boolean }) {
  const t = useT();
  const qc = useQueryClient();
  const regenerate = useRegenerateUserKey();
  const [key, setKey] = useState<string | null>(null);
  const [shown, setShown] = useState(false);
  const [status, setStatus] = useState<"" | "copied" | "failed">("");
  const [error, setError] = useState<unknown>(null);
  const exists = hasKey || key !== null;
  useEffect(() => {
    if (status !== "copied") {
      return;
    }
    const id = setTimeout(() => {
      setStatus("");
    }, 2500);
    return () => {
      clearTimeout(id);
    };
  }, [status]);

  const load = async (): Promise<string> => {
    if (key !== null) {
      return key;
    }
    const v = (await qc.query(userKeyQuery())).userKey;
    setKey(v);
    return v;
  };
  const toggle = async () => {
    if (shown) {
      setShown(false);
      return;
    }
    try {
      await load();
      setShown(true);
    } catch (err) {
      setError(err);
    }
  };
  const copy = async () => {
    try {
      setStatus((await copyText(await load())) ? "copied" : "failed");
    } catch {
      setStatus("failed");
    }
  };
  const make = () => {
    if (exists && !window.confirm(t.account.userKeyRegenerateConfirm)) {
      return;
    }
    regenerate.mutate(undefined, {
      onSuccess: (k) => {
        setKey(k.userKey);
        setShown(true);
      },
    });
  };
  const masked =
    key !== null ? "*".repeat(Math.max(0, key.length - 4)) + key.slice(-4) : "******************";
  return (
    <section aria-labelledby="profile-key" className={styles.section}>
      <h2 id="profile-key">{t.account.userKeySection}</h2>
      <p className="muted">{t.account.userKeyLead}</p>
      {exists ? (
        <p className={styles.key}>
          <code data-revealed={shown ? "true" : "false"}>
            {shown && key !== null ? key : masked}
          </code>
          <button
            type="button"
            className="small"
            aria-pressed={shown}
            aria-label={fmt(shown ? t.keys.hideLabel : t.keys.showLabel, {
              key: t.account.userKeyLabel,
            })}
            onClick={() => void toggle()}
          >
            {shown ? t.keys.hide : t.keys.show}
          </button>
          <button
            type="button"
            className="small"
            aria-label={fmt(t.keys.copyLabel, { key: t.account.userKeyLabel })}
            onClick={() => void copy()}
          >
            {t.keys.copy}
          </button>
          <span
            role="status"
            aria-live="polite"
            className={status === "failed" ? "error-text" : "muted"}
          >
            {status === "copied" ? t.keys.copied : status === "failed" ? t.keys.copyFailed : ""}
          </span>
        </p>
      ) : (
        <p>{t.account.userKeyNone}</p>
      )}
      {(error !== null || regenerate.isError) && (
        <Alert>{errorMessage(t, error ?? regenerate.error)}</Alert>
      )}
      <button type="button" onClick={make} disabled={regenerate.isPending}>
        {exists ? t.account.userKeyRegenerate : t.account.userKeyGenerate}
      </button>
    </section>
  );
}

function SessionsSection() {
  const t = useT();
  const [locale] = useLocale();
  const sessions = useMySessions();
  const revoke = useRevokeSession();
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });
  return (
    <section aria-labelledby="profile-sessions" className={styles.section}>
      <h2 id="profile-sessions">{t.account.sessionsSection}</h2>
      <p className="muted">{t.account.sessionsLead}</p>
      {sessions.isPending && <Loading />}
      {sessions.isError && <Alert>{errorMessage(t, sessions.error)}</Alert>}
      {revoke.isError && <Alert>{errorMessage(t, revoke.error)}</Alert>}
      {sessions.data && (
        <ul className={styles.sessions}>
          {sessions.data.map((s) => (
            <li key={s.id}>
              <div>
                <strong>{browserName(s.userAgent ?? "", t.account.sessionUnknownBrowser)}</strong>
                {s.current && <span className={styles.badge}>{t.account.sessionCurrent}</span>}
              </div>
              <div className="muted">
                {fmt(t.account.sessionDetail, {
                  created: dateFmt.format(new Date(s.created)),
                  seen: dateFmt.format(new Date(s.lastSeen)),
                  ip: s.ip ?? "-",
                })}
              </div>
              {!s.current && (
                <button
                  type="button"
                  className="small"
                  disabled={revoke.isPending}
                  aria-label={fmt(t.account.sessionRevokeLabel, {
                    browser: browserName(s.userAgent ?? "", t.account.sessionUnknownBrowser),
                  })}
                  onClick={() => {
                    revoke.mutate(s.id);
                  }}
                >
                  {t.account.sessionRevoke}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/** browserName gives a short label for a user agent string. */
export function browserName(ua: string, unknown: string): string {
  const pick = (re: RegExp, name: string) => (re.test(ua) ? name : "");
  const browser =
    pick(/Edg\//, "Edge") ||
    pick(/Firefox\//, "Firefox") ||
    pick(/Chrome\//, "Chrome") ||
    pick(/Safari\//, "Safari") ||
    pick(/curl\//, "curl");
  const os =
    pick(/Windows/, "Windows") ||
    pick(/Android/, "Android") ||
    pick(/iPhone|iPad/, "iOS") ||
    pick(/Mac OS X|Macintosh/, "macOS") ||
    pick(/Linux/, "Linux");
  const label = [browser, os].filter(Boolean).join(" / ");
  return label || unknown;
}
