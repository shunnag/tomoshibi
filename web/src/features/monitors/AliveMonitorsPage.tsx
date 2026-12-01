// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useId, useState, type SubmitEvent } from "react";
import { ApiError } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import { targetLabel, useTargets, type Target } from "../notify/hooks";
import {
  channelLabel,
  receptionState,
  useDeleteAlive,
  useMonitors,
  usePutAlive,
  type ChannelMonitors,
} from "./hooks";
import { Modal } from "./Modal";
import { MonitorTabs, NoTargetsNote, TargetSelect, useNow } from "./parts";
import styles from "./ui.module.css";

/**
 * AliveMonitorsPage is the receive monitor page (SPEC 4.11): per channel the
 * last reception coloured ok or late, the switch, the interval and the
 * target.
 */
export function AliveMonitorsPage() {
  const t = useT();
  const [locale] = useLocale();
  useDocumentTitle(t.aliveMonitors.title);
  const monitors = useMonitors();
  const targets = useTargets();
  const put = usePutAlive();
  const del = useDeleteAlive();
  const now = useNow(15_000);
  const [editing, setEditing] = useState<ChannelMonitors | null>(null);
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "medium" });
  const targetName = (id: number | null | undefined) => {
    const x = targets.data?.find((v) => v.id === id);
    return x ? targetLabel(x, t) : t.monitorForm.noTarget;
  };
  const error = put.error ?? del.error;
  // The switch shows the requested state at once, until the change is saved.
  const [requested, setRequested] = useState<Record<number, boolean>>({});
  const switching = (ch: number): boolean | undefined => requested[ch];
  const toggle = (ch: number, active: boolean) => {
    setRequested((r) => ({ ...r, [ch]: active }));
    put.mutate(
      { ch, body: { active } },
      {
        onSettled: () => {
          setRequested((r) =>
            Object.fromEntries(Object.entries(r).filter(([k]) => k !== String(ch))),
          );
        },
      },
    );
  };

  return (
    <section>
      <div className={styles.head}>
        <h1>{t.aliveMonitors.title}</h1>
      </div>
      <MonitorTabs />
      <p className="muted">{t.aliveMonitors.lead}</p>
      <NoTargetsNote targets={targets.data} />
      {error && <Alert>{errorMessage(t, error)}</Alert>}
      {monitors.isPending && <Loading />}
      {monitors.isError && <Alert>{errorMessage(t, monitors.error)}</Alert>}
      {monitors.data?.length === 0 && <p>{t.aliveMonitors.empty}</p>}
      {monitors.data && monitors.data.length > 0 && (
        <table className={styles.table}>
          <caption className="visually-hidden">{t.aliveMonitors.caption}</caption>
          <thead>
            <tr>
              <th scope="col">{t.aliveMonitors.channel}</th>
              <th scope="col">{t.aliveMonitors.lastPost}</th>
              <th scope="col">{t.aliveMonitors.switch}</th>
              <th scope="col">{t.aliveMonitors.minutes}</th>
              <th scope="col">{t.aliveMonitors.target}</th>
              <th scope="col">{t.aliveMonitors.actions}</th>
            </tr>
          </thead>
          <tbody>
            {monitors.data.map((c) => {
              const name = channelLabel(c, t);
              const a = c.alive;
              const state = receptionState(c.lastPost, a?.minutes, now);
              return (
                <tr key={c.channel} data-channel={c.channel}>
                  <th scope="row">{name}</th>
                  <td data-label={t.aliveMonitors.lastPost}>
                    {c.lastPost ? (
                      <>
                        <time dateTime={c.lastPost}>{dateFmt.format(new Date(c.lastPost))}</time>{" "}
                        {a && (
                          <span className={state === "late" ? styles.late : styles.ok}>
                            {state === "late" ? t.aliveMonitors.late : t.aliveMonitors.ok}
                          </span>
                        )}
                      </>
                    ) : (
                      "-"
                    )}
                  </td>
                  <td data-label={t.aliveMonitors.switch}>
                    {a ? (
                      <label className={styles.switch}>
                        <input
                          type="checkbox"
                          role="switch"
                          checked={switching(c.channel) ?? a.active}
                          aria-checked={switching(c.channel) ?? a.active}
                          aria-label={fmt(t.aliveMonitors.switchLabel, { name })}
                          disabled={put.isPending}
                          onChange={(e) => {
                            toggle(c.channel, e.target.checked);
                          }}
                        />
                        {a.notified && (
                          <span className={styles.warn}>{t.aliveMonitors.notified}</span>
                        )}
                      </label>
                    ) : (
                      <span className="muted">{t.aliveMonitors.notSet}</span>
                    )}
                  </td>
                  <td data-label={t.aliveMonitors.minutes}>
                    {a ? fmt(t.aliveMonitors.minutesValue, { n: a.minutes }) : "-"}
                  </td>
                  <td data-label={t.aliveMonitors.target}>{a ? targetName(a.notify) : "-"}</td>
                  <td data-label={t.aliveMonitors.actions}>
                    <span className={styles.actions}>
                      <button
                        type="button"
                        className="small"
                        aria-label={fmt(t.aliveMonitors.setLabel, { name })}
                        onClick={() => {
                          setEditing(c);
                        }}
                      >
                        {t.aliveMonitors.set}
                      </button>
                      {a && (
                        <button
                          type="button"
                          className="small"
                          aria-label={fmt(t.aliveMonitors.removeLabel, { name })}
                          disabled={del.isPending}
                          onClick={() => {
                            if (window.confirm(fmt(t.aliveMonitors.removeConfirm, { name }))) {
                              del.mutate(c.channel);
                            }
                          }}
                        >
                          {t.aliveMonitors.remove}
                        </button>
                      )}
                    </span>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      {editing && (
        <AliveDialog
          channel={editing}
          targets={targets.data ?? []}
          onClose={() => {
            setEditing(null);
          }}
        />
      )}
    </section>
  );
}

function AliveDialog({
  channel,
  targets,
  onClose,
}: {
  channel: ChannelMonitors;
  targets: readonly Target[];
  onClose: () => void;
}) {
  const t = useT();
  const put = usePutAlive();
  const a = channel.alive;
  const [minutes, setMinutes] = useState(a ? String(a.minutes) : "30");
  const [notify, setNotify] = useState<number | null>(
    a?.notify ?? targets.find((x) => x.usable)?.id ?? null,
  );
  const [active, setActive] = useState(a ? a.active : true);
  const targetId = useId();
  const listId = useId();
  const codes = put.error instanceof ApiError ? put.error.fieldCodes() : {};
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    put.mutate(
      { ch: channel.channel, body: { minutes: minutes.trim(), notify: notify ?? "", active } },
      { onSuccess: onClose },
    );
  };
  return (
    <Modal
      title={fmt(t.aliveMonitors.dialogTitle, { name: channelLabel(channel, t) })}
      onClose={onClose}
    >
      <form className={formStyles.form} onSubmit={submit} noValidate>
        <Field
          label={t.aliveMonitors.minutesField}
          help={t.aliveMonitors.minutesHelp}
          error={fieldMessage(t, "minutes", codes.minutes)}
        >
          {(p) => (
            <>
              <input
                {...p}
                type="number"
                min={1}
                max={10080}
                inputMode="numeric"
                list={listId}
                value={minutes}
                onChange={(e) => {
                  setMinutes(e.target.value);
                }}
              />
              <datalist id={listId}>
                {[15, 20, 30, 45, 60, 180, 360, 720, 1440].map((n) => (
                  <option key={n} value={n} />
                ))}
              </datalist>
            </>
          )}
        </Field>
        <div className={formStyles.field}>
          <label htmlFor={targetId}>{t.monitorForm.target}</label>
          <TargetSelect id={targetId} value={notify} targets={targets} onChange={setNotify} />
          {notify === null && <p className={formStyles.help}>{t.monitorForm.notifyMissing}</p>}
          {fieldMessage(t, "notify", codes.notify) && (
            <p className={formStyles.error}>{fieldMessage(t, "notify", codes.notify)}</p>
          )}
        </div>
        <label className={formStyles.choice}>
          <input
            type="checkbox"
            checked={active}
            onChange={(e) => {
              setActive(e.target.checked);
            }}
          />
          {t.aliveMonitors.activeField}
        </label>
        {put.error && !(put.error instanceof ApiError && put.error.errors.length > 0) && (
          <Alert>{errorMessage(t, put.error)}</Alert>
        )}
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={put.isPending}>
            {put.isPending ? t.monitorForm.saving : t.monitorForm.save}
          </button>
          <button type="button" onClick={onClose}>
            {t.monitorForm.cancel}
          </button>
        </div>
      </form>
    </Modal>
  );
}
