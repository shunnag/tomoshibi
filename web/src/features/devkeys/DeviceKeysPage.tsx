// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState, type SubmitEvent } from "react";
import { Link } from "react-router";
import { ApiError } from "../../api";
import { ConfirmDialog } from "../../app/ConfirmDialog";
import { Alert, errorMessage, Field, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { useMeta, useSession } from "../auth/hooks";
import { UserKeySection } from "../auth/ProfilePage";
import { displayName, useChannels, useSetDeviceKeys, type Channel } from "../channels/hooks";
import styles from "./DeviceKeysPage.module.css";

/** utf8Length is the length of s in bytes (the server limits device keys in bytes). */
export function utf8Length(s: string): number {
  return new TextEncoder().encode(s).length;
}

function hasControl(s: string): boolean {
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c < 0x20 || (c >= 0x7f && c < 0xa0)) {
      return true;
    }
  }
  return false;
}

/** keyProblem checks a new device key against SPEC 2.3; "" when it is acceptable. */
export function keyProblem(
  t: Messages,
  key: string,
  existing: readonly string[],
  maxBytes: number,
): string {
  if (key === "") {
    return t.deviceKeys.required;
  }
  if (utf8Length(key) > maxBytes) {
    return fmt(t.deviceKeys.tooLong, { max: maxBytes });
  }
  if (hasControl(key)) {
    return t.deviceKeys.invalid;
  }
  if (existing.includes(key)) {
    return t.deviceKeys.duplicate;
  }
  return "";
}

function channelLabel(t: Messages, c: Channel): string {
  return displayName(c.name) || fmt(t.channels.untitled, { id: c.id });
}

/**
 * DeviceKeysPage lists the device keys of every channel (SPEC 2.3, 4.4):
 * a device presents its user key and its own device key and receives the
 * channel id and write key. Keys are added in a dialog and deleted after a
 * confirmation; at most quota.devkeys_per_channel per channel, unique among
 * the user's channels.
 */
export function DeviceKeysPage() {
  const t = useT();
  useDocumentTitle(t.deviceKeys.title);
  const channels = useChannels();
  const meta = useMeta();
  const session = useSession();
  const user = session.data?.kind === "full" ? session.data.user : null;
  const save = useSetDeviceKeys();
  const max = meta.data?.limits?.devkeysPerChannel ?? 4;
  const [adding, setAdding] = useState<Channel | null>(null);
  const [removing, setRemoving] = useState<{ channel: Channel; key: string } | null>(null);
  const [status, setStatus] = useState("");

  return (
    <section>
      <h1>{t.deviceKeys.title}</h1>
      <p className="muted">{t.deviceKeys.lead}</p>
      {user && (
        <div className={styles.userKey}>
          <UserKeySection hasKey={user.hasUserKey} />
        </div>
      )}
      <p role="status" aria-live="polite" className={styles.ok}>
        {status}
      </p>
      {channels.isPending && <Loading />}
      {channels.isError && <Alert>{errorMessage(t, channels.error)}</Alert>}
      {channels.data?.length === 0 && (
        <p>
          {t.deviceKeys.noChannels} <Link to="/channels">{t.deviceKeys.toChannels}</Link>
        </p>
      )}
      {channels.data && channels.data.length > 0 && (
        <table className={styles.table}>
          <caption className="visually-hidden">{t.deviceKeys.caption}</caption>
          <thead>
            <tr>
              <th scope="col">{t.deviceKeys.channel}</th>
              <th scope="col">{t.deviceKeys.keys}</th>
              <th scope="col">{t.deviceKeys.actions}</th>
            </tr>
          </thead>
          <tbody>
            {channels.data.map((c) => (
              <tr key={c.id} data-channel={c.id}>
                <th scope="row" data-label={t.deviceKeys.channel}>
                  {channelLabel(t, c)} <span className="muted">({c.id})</span>
                </th>
                <td data-label={t.deviceKeys.keys}>
                  {c.deviceKeys.length === 0 ? (
                    <span className="muted">{t.deviceKeys.none}</span>
                  ) : (
                    <ul className={styles.keys}>
                      {c.deviceKeys.map((k) => (
                        <li key={k}>
                          <code>{k}</code>
                          <button
                            type="button"
                            className="small"
                            aria-label={fmt(t.deviceKeys.deleteLabel, {
                              key: k,
                              channel: channelLabel(t, c),
                            })}
                            onClick={() => {
                              save.reset();
                              setRemoving({ channel: c, key: k });
                            }}
                          >
                            {t.deviceKeys.delete}
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </td>
                <td data-label={t.deviceKeys.actions}>
                  <button
                    type="button"
                    className="small"
                    disabled={c.deviceKeys.length >= max}
                    aria-label={fmt(t.deviceKeys.addLabel, { channel: channelLabel(t, c) })}
                    onClick={() => {
                      save.reset();
                      setAdding(c);
                    }}
                  >
                    {t.deviceKeys.add}
                  </button>
                  {c.deviceKeys.length >= max && (
                    <span className="muted"> {fmt(t.deviceKeys.full, { max })}</span>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {adding && (
        <AddKeyDialog
          channel={adding}
          label={channelLabel(t, adding)}
          busy={save.isPending}
          serverError={save.error}
          onAdd={(key) => {
            save.mutate(
              { ch: adding.id, keys: [...adding.deviceKeys, key] },
              {
                onSuccess: () => {
                  setStatus(fmt(t.deviceKeys.added, { key }));
                  setAdding(null);
                },
              },
            );
          }}
          onClose={() => {
            setAdding(null);
          }}
        />
      )}
      {removing && (
        <ConfirmDialog
          title={t.deviceKeys.deleteTitle}
          confirmLabel={t.deviceKeys.deleteConfirm}
          cancelLabel={t.chartDialog.cancel}
          busy={save.isPending}
          error={save.error ? errorMessage(t, save.error) : undefined}
          onConfirm={() => {
            const { channel, key } = removing;
            save.mutate(
              { ch: channel.id, keys: channel.deviceKeys.filter((k) => k !== key) },
              {
                onSuccess: () => {
                  setStatus(fmt(t.deviceKeys.deleted, { key }));
                  setRemoving(null);
                },
              },
            );
          }}
          onClose={() => {
            setRemoving(null);
          }}
        >
          <p>
            {fmt(t.deviceKeys.deleteBody, {
              key: removing.key,
              channel: channelLabel(t, removing.channel),
            })}
          </p>
        </ConfirmDialog>
      )}
    </section>
  );
}

/** AddKeyDialog asks for a new device key of a channel. */
function AddKeyDialog({
  channel,
  label,
  busy,
  serverError,
  onAdd,
  onClose,
}: {
  channel: Channel;
  label: string;
  busy: boolean;
  serverError: Error | null;
  onAdd: (key: string) => void;
  onClose: () => void;
}) {
  const t = useT();
  const formId = "add-device-key-form";
  const [key, setKey] = useState("");
  const [problem, setProblem] = useState("");
  const submit = (e?: SubmitEvent<HTMLFormElement>) => {
    e?.preventDefault();
    const p = keyProblem(t, key, channel.deviceKeys, 20);
    setProblem(p);
    if (!p) {
      onAdd(key);
    }
  };
  const server =
    serverError instanceof ApiError && serverError.code === "conflict"
      ? t.deviceKeys.conflict
      : serverError
        ? errorMessage(t, serverError)
        : "";
  return (
    <ConfirmDialog
      title={fmt(t.deviceKeys.addTitle, { channel: label })}
      confirmLabel={t.deviceKeys.addConfirm}
      cancelLabel={t.chartDialog.cancel}
      danger={false}
      focusCancel={false}
      busy={busy}
      error={problem || server || undefined}
      onConfirm={() => {
        submit();
      }}
      onClose={onClose}
    >
      <form id={formId} className={formStyles.form} onSubmit={submit} noValidate>
        <Field label={t.deviceKeys.newKey} help={t.deviceKeys.newKeyHelp}>
          {(p) => (
            <input
              {...p}
              type="text"
              maxLength={20}
              autoComplete="off"
              spellCheck={false}
              value={key}
              onChange={(e) => {
                setKey(e.target.value);
              }}
            />
          )}
        </Field>
      </form>
    </ConfirmDialog>
  );
}
