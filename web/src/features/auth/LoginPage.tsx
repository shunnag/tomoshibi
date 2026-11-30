// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState, type SubmitEvent } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";
import { isStatus } from "../../api";
import { Alert, Field, errorMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import { safeNext, useLogin, useMeta, useSession } from "./hooks";

export function LoginPage() {
  const t = useT();
  useDocumentTitle(t.login.title);
  const [params] = useSearchParams();
  const next = safeNext(params.get("next"));
  const session = useSession();
  const meta = useMeta();
  const login = useLogin();
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");

  if (session.isPending) {
    return <Loading />;
  }
  if (session.data?.kind === "full" && !login.isSuccess) {
    return <Navigate to={next} replace />;
  }
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    login.mutate(
      { email: email.trim(), password },
      { onSuccess: () => void navigate(next, { replace: true }) },
    );
  };
  const failed = login.error
    ? isStatus(login.error, 401, 400)
      ? t.login.failed
      : errorMessage(t, login.error)
    : undefined;
  return (
    <section className={formStyles.page}>
      <h1>{t.login.title}</h1>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        {failed && <Alert>{failed}</Alert>}
        <Field label={t.login.email}>
          {(p) => (
            <input
              {...p}
              type="email"
              name="email"
              autoComplete="username"
              required
              value={email}
              onChange={(e) => {
                setEmail(e.target.value);
              }}
            />
          )}
        </Field>
        <Field label={t.login.password}>
          {(p) => (
            <input
              {...p}
              type="password"
              name="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => {
                setPassword(e.target.value);
              }}
            />
          )}
        </Field>
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={login.isPending}>
            {login.isPending ? t.login.submitting : t.login.submit}
          </button>
        </div>
      </form>
      <p className={formStyles.actions}>
        <Link to="/password/forgot">{t.account.forgotLink}</Link>
        {meta.data?.signup === "open" && meta.data.mailLinks === true && (
          <Link to="/signup">{t.account.signupLink}</Link>
        )}
      </p>
    </section>
  );
}
