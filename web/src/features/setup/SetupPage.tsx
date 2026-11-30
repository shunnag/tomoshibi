// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMemo, useState, type SubmitEvent } from "react";
import { Link, Navigate, useNavigate } from "react-router";
import { ApiError } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import { useMeta, useSetup } from "../auth/hooks";

const defaultZone = "Asia/Tokyo";

function zoneNames(): string[] {
  try {
    return Intl.supportedValuesOf("timeZone");
  } catch {
    return [defaultZone, "UTC"];
  }
}

/** SetupPage creates the instance owner with the one-time setup code. */
export function SetupPage() {
  const t = useT();
  useDocumentTitle(t.setup.title);
  const meta = useMeta();
  const setup = useSetup();
  const navigate = useNavigate();
  const zones = useMemo(() => zoneNames(), []);
  const [form, setForm] = useState({
    code: "",
    email: "",
    name: "",
    password: "",
    confirm: "",
    timezone: defaultZone,
    mapTiles: "osm" as "osm" | "none",
  });
  const [mismatch, setMismatch] = useState(false);
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => {
    setForm((f) => ({ ...f, [k]: e.target.value }));
  };

  if (meta.isPending) {
    return <Loading />;
  }
  if (meta.data && !meta.data.setupNeeded && !setup.isSuccess) {
    return (
      <section className={formStyles.page}>
        <h1>{t.setup.title}</h1>
        <p>{t.setup.alreadyDone}</p>
        <Link to="/login">{t.nav.login}</Link>
      </section>
    );
  }
  if (setup.isSuccess) {
    return <Navigate to="/channels" replace />;
  }

  const fields = setup.error instanceof ApiError ? setup.error.fieldCodes() : {};
  const fieldError = (name: string) => fieldMessage(t, name, fields[name]);
  let alert: string | undefined;
  if (setup.error instanceof ApiError && setup.error.code === "invalid_setup_code") {
    alert = t.setup.wrongCode;
  } else if (setup.error instanceof ApiError && setup.error.code === "setup_done") {
    alert = t.setup.alreadyDone;
  } else if (setup.error instanceof ApiError && setup.error.code === "setup_host") {
    alert = t.setup.wrongHost;
  } else if (setup.error) {
    alert = errorMessage(t, setup.error);
  }

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (form.password !== form.confirm) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    setup.mutate(
      {
        code: form.code.trim(),
        email: form.email.trim(),
        password: form.password,
        name: form.name.trim(),
        timezone: form.timezone.trim() || defaultZone,
        mapTiles: form.mapTiles,
      },
      { onSuccess: () => void navigate("/channels", { replace: true }) },
    );
  };

  return (
    <section className={formStyles.page}>
      <h1>{t.setup.title}</h1>
      <p>{t.setup.lead}</p>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        {alert && <Alert>{alert}</Alert>}
        <Field label={t.setup.code} help={t.setup.codeHelp} error={fieldError("code")}>
          {(p) => (
            <input
              {...p}
              name="code"
              autoComplete="one-time-code"
              spellCheck={false}
              required
              value={form.code}
              onChange={set("code")}
            />
          )}
        </Field>
        <Field label={t.setup.email} error={fieldError("email")}>
          {(p) => (
            <input
              {...p}
              type="email"
              name="email"
              autoComplete="username"
              required
              value={form.email}
              onChange={set("email")}
            />
          )}
        </Field>
        <Field label={t.setup.name} help={t.setup.nameHelp} error={fieldError("name")}>
          {(p) => (
            <input
              {...p}
              name="name"
              autoComplete="nickname"
              maxLength={32}
              value={form.name}
              onChange={set("name")}
            />
          )}
        </Field>
        <Field label={t.setup.password} help={t.setup.passwordHelp} error={fieldError("password")}>
          {(p) => (
            <input
              {...p}
              type="password"
              name="password"
              autoComplete="new-password"
              required
              minLength={8}
              value={form.password}
              onChange={set("password")}
            />
          )}
        </Field>
        <Field
          label={t.setup.passwordConfirm}
          error={mismatch ? t.setup.passwordMismatch : undefined}
        >
          {(p) => (
            <input
              {...p}
              type="password"
              name="confirm"
              autoComplete="new-password"
              required
              value={form.confirm}
              onChange={set("confirm")}
            />
          )}
        </Field>
        <Field label={t.setup.timezone} help={t.setup.timezoneHelp} error={fieldError("timezone")}>
          {(p) => (
            <>
              <input
                {...p}
                name="timezone"
                list="setup-zones"
                spellCheck={false}
                value={form.timezone}
                onChange={set("timezone")}
              />
              <datalist id="setup-zones">
                {zones.map((z) => (
                  <option key={z} value={z} />
                ))}
              </datalist>
            </>
          )}
        </Field>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.setup.mapTiles}</legend>
          {(["osm", "none"] as const).map((v) => (
            <label key={v} className={formStyles.choice}>
              <input
                type="radio"
                name="mapTiles"
                value={v}
                checked={form.mapTiles === v}
                onChange={() => {
                  setForm((f) => ({ ...f, mapTiles: v }));
                }}
              />
              <span>
                {v === "osm" ? t.setup.mapOsm : t.setup.mapNone}
                <br />
                <span className={formStyles.help}>
                  {v === "osm" ? t.setup.mapOsmHelp : t.setup.mapNoneHelp}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={setup.isPending}>
            {setup.isPending ? t.setup.submitting : t.setup.submit}
          </button>
        </div>
      </form>
    </section>
  );
}
