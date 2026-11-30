// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useId, type ReactNode } from "react";
import { ApiError } from "../api";
import { fmt, useT } from "../i18n";
import type { Messages } from "../i18n/ja";
import styles from "./forms.module.css";

export { styles as formStyles };

/** Field renders a labelled input with help and error texts linked by id. */
export function Field({
  label,
  help,
  error,
  children,
}: {
  label: string;
  help?: string;
  error?: string;
  children: (props: {
    id: string;
    "aria-describedby"?: string;
    "aria-invalid"?: boolean;
  }) => ReactNode;
}) {
  const id = useId();
  const helpId = help ? id + "-help" : undefined;
  const errId = error ? id + "-error" : undefined;
  const describedBy = [helpId, errId].filter(Boolean).join(" ") || undefined;
  return (
    <div className={styles.field}>
      <label htmlFor={id}>{label}</label>
      {children({
        id,
        ...(describedBy ? { "aria-describedby": describedBy } : {}),
        ...(error ? { "aria-invalid": true } : {}),
      })}
      {help && (
        <p id={helpId} className={styles.help}>
          {help}
        </p>
      )}
      {error && (
        <p id={errId} className={styles.error}>
          {error}
        </p>
      )}
    </div>
  );
}

/** fieldMessage words a server-side field error code. */
export function fieldMessage(
  t: Messages,
  field: string,
  code: string | undefined,
): string | undefined {
  switch (code) {
    case undefined:
      return undefined;
    case "required":
      return t.errors.required;
    case "too_short":
      return t.errors.passwordTooShort;
    case "too_long":
      return field === "password" ? t.errors.passwordTooLong : t.errors.tooLong;
    case "too_common":
      return t.errors.passwordTooCommon;
    case "equals_email":
      return t.errors.passwordEqualsEmail;
    case "private_target":
      return t.errors.privateTarget;
    case "not_own_address":
      return t.errors.notOwnAddress;
    case "invalid":
      if (field === "email") {
        return t.errors.invalidEmail;
      }
      if (field === "timezone") {
        return t.errors.invalidTimezone;
      }
      return t.errors.invalid;
  }
  return t.errors.invalid;
}

/** errorMessage words any failed call for a page-level alert. */
export function errorMessage(t: Messages, err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case "network":
        return t.errors.network;
      case "rate_limited":
        return fmt(t.errors.rateLimited, { seconds: err.retryAfter ?? 60 });
      case "quota_exceeded":
        return fmt(t.errors.quota, { max: err.max ?? 0 });
      case "forbidden":
        return t.errors.forbidden;
      case "invalid_input":
        return t.errors.invalid;
    }
  }
  return t.errors.generic;
}

/** Alert shows a page-level error, announced to screen readers. */
export function Alert({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="alert">
      {children}
    </p>
  );
}

/** useErrorText is errorMessage bound to the active locale. */
export function useErrorText(): (err: unknown) => string {
  const t = useT();
  return (err: unknown) => errorMessage(t, err);
}
