// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Field } from "../../app/forms";
import { useT } from "../../i18n";

/**
 * PasswordPair asks for a new password twice. The confirmation error is
 * shown on the second field; server-side policy errors on the first.
 */
export function PasswordPair({
  password,
  confirm,
  onPassword,
  onConfirm,
  error,
  mismatch,
  label,
}: {
  password: string;
  confirm: string;
  onPassword: (v: string) => void;
  onConfirm: (v: string) => void;
  error?: string | undefined;
  mismatch: boolean;
  label?: string;
}) {
  const t = useT();
  return (
    <>
      <Field label={label ?? t.account.newPassword} help={t.account.passwordHelp} error={error}>
        {(p) => (
          <input
            {...p}
            type="password"
            name="new-password"
            autoComplete="new-password"
            required
            value={password}
            onChange={(e) => {
              onPassword(e.target.value);
            }}
          />
        )}
      </Field>
      <Field label={t.account.confirmPassword} error={mismatch ? t.account.mismatch : undefined}>
        {(p) => (
          <input
            {...p}
            type="password"
            name="confirm-password"
            autoComplete="new-password"
            required
            value={confirm}
            onChange={(e) => {
              onConfirm(e.target.value);
            }}
          />
        )}
      </Field>
    </>
  );
}
