// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Pages reached without a session: sign-up, its confirmation, activation,
// forgotten password, password reset and invitation acceptance. Links
// arrive by e-mail or from an administrator; the token is read from ?t=.
import { useState, type SubmitEvent } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";
import { ApiError, isStatus } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import {
  useAcceptInvite,
  useActivate,
  useForgotPassword,
  useResetPassword,
  useSignup,
} from "./accountHooks";
import { useMeta } from "./hooks";
import { PasswordPair } from "./PasswordPair";

function useToken(): string {
  const [params] = useSearchParams();
  return (params.get("t") ?? "").trim();
}

function MissingToken() {
  const t = useT();
  return <Alert>{t.account.missingToken}</Alert>;
}

/** SignupPage: self-service sign-up when auth.signup is open and e-mail works. */
export function SignupPage() {
  const t = useT();
  useDocumentTitle(t.account.signupTitle);
  const meta = useMeta();
  const signup = useSignup();
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  if (meta.isPending) {
    return <Loading />;
  }
  const open = meta.data?.signup === "open" && meta.data.mailLinks === true;
  if (!open) {
    return (
      <section className={formStyles.page}>
        <h1>{t.account.signupTitle}</h1>
        <p>{t.account.signupClosed}</p>
        <Link to="/login">{t.nav.login}</Link>
      </section>
    );
  }
  const fields = signup.error instanceof ApiError ? signup.error.fieldCodes() : {};
  // No password here: whoever opens the mailed link chooses it (ActivatePage).
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    signup.mutate(
      { email: email.trim() },
      { onSuccess: () => void navigate("/signup/sent", { replace: true }) },
    );
  };
  return (
    <section className={formStyles.page}>
      <h1>{t.account.signupTitle}</h1>
      <p>{t.account.signupLead}</p>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        {signup.error && !fields.email && <Alert>{errorMessage(t, signup.error)}</Alert>}
        <Field label={t.account.email} error={fieldMessage(t, "email", fields.email)}>
          {(p) => (
            <input
              {...p}
              type="email"
              name="email"
              autoComplete="email"
              required
              value={email}
              onChange={(e) => {
                setEmail(e.target.value);
              }}
            />
          )}
        </Field>
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={signup.isPending}>
            {t.account.signupSubmit}
          </button>
          <Link to="/login">{t.nav.login}</Link>
        </div>
      </form>
    </section>
  );
}

/** SignupSentPage tells the visitor to open the mailed link. */
export function SignupSentPage() {
  const t = useT();
  useDocumentTitle(t.account.signupSentTitle);
  return (
    <section className={formStyles.page}>
      <h1>{t.account.signupSentTitle}</h1>
      <p>{t.account.signupSentBody}</p>
    </section>
  );
}

/**
 * ActivatePage activates an account with the mailed link: the link holder
 * chooses the password here (the sign-up request keeps none). It waits for
 * the form, so that mail scanners that open links do not use them up.
 */
export function ActivatePage() {
  const t = useT();
  useDocumentTitle(t.account.activateTitle);
  const token = useToken();
  const activate = useActivate();
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  if (activate.isSuccess) {
    return <Navigate to="/channels" replace />;
  }
  const fields = activate.error instanceof ApiError ? activate.error.fieldCodes() : {};
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (password !== confirm) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    activate.mutate({ token, password });
  };
  return (
    <section className={formStyles.page}>
      <h1>{t.account.activateTitle}</h1>
      {!token ? (
        <MissingToken />
      ) : (
        <form className={formStyles.form} onSubmit={submit} noValidate>
          <p>{t.account.activateLead}</p>
          {activate.error && !fields.password && (
            <Alert>
              {isStatus(activate.error, 404)
                ? t.account.linkInvalid
                : errorMessage(t, activate.error)}
            </Alert>
          )}
          <PasswordPair
            label={t.account.password}
            password={password}
            confirm={confirm}
            onPassword={setPassword}
            onConfirm={setConfirm}
            error={fieldMessage(t, "password", fields.password)}
            mismatch={mismatch}
          />
          <div className={formStyles.actions}>
            <button type="submit" className="primary" disabled={activate.isPending}>
              {t.account.activateSubmit}
            </button>
          </div>
        </form>
      )}
    </section>
  );
}

/** ForgotPasswordPage asks for a reset e-mail, or explains the alternative. */
export function ForgotPasswordPage() {
  const t = useT();
  useDocumentTitle(t.account.forgotTitle);
  const meta = useMeta();
  const forgot = useForgotPassword();
  const [email, setEmail] = useState("");
  if (meta.isPending) {
    return <Loading />;
  }
  if (!meta.data?.mailLinks) {
    return (
      <section className={formStyles.page}>
        <h1>{t.account.forgotTitle}</h1>
        <p>{t.account.forgotNoMail}</p>
        <Link to="/login">{t.nav.login}</Link>
      </section>
    );
  }
  const fields = forgot.error instanceof ApiError ? forgot.error.fieldCodes() : {};
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    forgot.mutate(email.trim());
  };
  return (
    <section className={formStyles.page}>
      <h1>{t.account.forgotTitle}</h1>
      {forgot.isSuccess ? (
        <p role="status">{t.account.forgotSent}</p>
      ) : (
        <form className={formStyles.form} onSubmit={submit} noValidate>
          <p>{t.account.forgotLead}</p>
          {forgot.error && !fields.email && <Alert>{errorMessage(t, forgot.error)}</Alert>}
          <Field label={t.account.email} error={fieldMessage(t, "email", fields.email)}>
            {(p) => (
              <input
                {...p}
                type="email"
                name="email"
                autoComplete="email"
                required
                value={email}
                onChange={(e) => {
                  setEmail(e.target.value);
                }}
              />
            )}
          </Field>
          <div className={formStyles.actions}>
            <button type="submit" className="primary" disabled={forgot.isPending}>
              {t.account.forgotSubmit}
            </button>
          </div>
        </form>
      )}
      <Link to="/login">{t.nav.login}</Link>
    </section>
  );
}

/** ResetPasswordPage sets a new password with a reset link. */
export function ResetPasswordPage() {
  const t = useT();
  useDocumentTitle(t.account.resetTitle);
  const token = useToken();
  const reset = useResetPassword();
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  if (reset.isSuccess) {
    return (
      <section className={formStyles.page}>
        <h1>{t.account.resetTitle}</h1>
        <p role="status">{t.account.resetDone}</p>
        <Link to="/login">{t.nav.login}</Link>
      </section>
    );
  }
  const fields = reset.error instanceof ApiError ? reset.error.fieldCodes() : {};
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (password !== confirm) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    reset.mutate({ token, password });
  };
  return (
    <section className={formStyles.page}>
      <h1>{t.account.resetTitle}</h1>
      {!token ? (
        <MissingToken />
      ) : (
        <form className={formStyles.form} onSubmit={submit} noValidate>
          <p>{t.account.resetLead}</p>
          {reset.error && !fields.password && (
            <Alert>
              {isStatus(reset.error, 404) ? t.account.linkInvalid : errorMessage(t, reset.error)}
            </Alert>
          )}
          <PasswordPair
            password={password}
            confirm={confirm}
            onPassword={setPassword}
            onConfirm={setConfirm}
            error={fieldMessage(t, "password", fields.password)}
            mismatch={mismatch}
          />
          <div className={formStyles.actions}>
            <button type="submit" className="primary" disabled={reset.isPending}>
              {t.account.resetSubmit}
            </button>
          </div>
        </form>
      )}
    </section>
  );
}

/** InvitePage accepts an invitation: name and password, then logged in. */
export function InvitePage() {
  const t = useT();
  useDocumentTitle(t.account.inviteTitle);
  const token = useToken();
  const accept = useAcceptInvite();
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const fields = accept.error instanceof ApiError ? accept.error.fieldCodes() : {};
  let alert: string | undefined;
  if (isStatus(accept.error, 404)) {
    alert = t.account.linkInvalid;
  } else if (isStatus(accept.error, 409)) {
    alert = t.account.inviteTaken;
  } else if (accept.error && !fields.password && !fields.name) {
    alert = errorMessage(t, accept.error);
  }
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (password !== confirm) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    accept.mutate(
      { token, password, name: name.trim() },
      { onSuccess: () => void navigate("/channels", { replace: true }) },
    );
  };
  return (
    <section className={formStyles.page}>
      <h1>{t.account.inviteTitle}</h1>
      {!token ? (
        <MissingToken />
      ) : (
        <form className={formStyles.form} onSubmit={submit} noValidate>
          <p>{t.account.inviteLead}</p>
          {alert && <Alert>{alert}</Alert>}
          <Field
            label={t.account.displayName}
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
                }}
              />
            )}
          </Field>
          <PasswordPair
            label={t.account.password}
            password={password}
            confirm={confirm}
            onPassword={setPassword}
            onConfirm={setConfirm}
            error={fieldMessage(t, "password", fields.password)}
            mismatch={mismatch}
          />
          <div className={formStyles.actions}>
            <button type="submit" className="primary" disabled={accept.isPending}>
              {t.account.inviteSubmit}
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
