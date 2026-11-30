// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Fragment, useState, type SubmitEvent } from "react";
import { ApiError } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { useMeta } from "../auth/hooks";
import { Modal } from "../monitors/Modal";
import styles from "../monitors/ui.module.css";
import {
  serviceLabel,
  targetLabel,
  useDeleteTarget,
  useSaveTarget,
  useTargetLog,
  useTargets,
  useTestTarget,
  type Target,
  type TargetInput,
  type TargetPatch,
} from "./hooks";

/** LINE's own documentation of the Messaging API (DESIGN 13.2: link, do not quote). */
const lineDocs = "https://developers.line.biz/ja/docs/messaging-api/";

/**
 * NotifyPage lists the notification targets (SPEC 4.11, DESIGN 13.2) with a
 * test button, the delivery log, editing and deletion; parameters are shown
 * masked only.
 */
export function NotifyPage() {
  const t = useT();
  useDocumentTitle(t.notifyPage.title);
  const targets = useTargets();
  const del = useDeleteTarget();
  const [editing, setEditing] = useState<Target | "new" | null>(null);
  const [logOpen, setLogOpen] = useState<number | null>(null);

  return (
    <section>
      <div className={styles.head}>
        <h1>{t.notifyPage.title}</h1>
        <button
          type="button"
          className="primary"
          onClick={() => {
            setEditing("new");
          }}
        >
          {t.notifyPage.add}
        </button>
      </div>
      <p className="muted">{t.notifyPage.lead}</p>
      {del.error && <Alert>{errorMessage(t, del.error)}</Alert>}
      {targets.isPending && <Loading />}
      {targets.isError && <Alert>{errorMessage(t, targets.error)}</Alert>}
      {targets.data?.length === 0 && <p>{t.notifyPage.empty}</p>}
      {targets.data && targets.data.length > 0 && (
        <table className={styles.table}>
          <caption className="visually-hidden">{t.notifyPage.caption}</caption>
          <thead>
            <tr>
              <th scope="col">{t.notifyPage.name}</th>
              <th scope="col">{t.notifyPage.id}</th>
              <th scope="col">{t.notifyPage.method}</th>
              <th scope="col">{t.notifyPage.destination}</th>
              <th scope="col">{t.notifyPage.actions}</th>
            </tr>
          </thead>
          <tbody>
            {targets.data.map((x) => (
              <Fragment key={x.id}>
                <TargetRow
                  target={x}
                  logOpen={logOpen === x.id}
                  onToggleLog={() => {
                    setLogOpen(logOpen === x.id ? null : x.id);
                  }}
                  onEdit={() => {
                    setEditing(x);
                  }}
                  onDelete={() => {
                    if (
                      window.confirm(fmt(t.notifyPage.removeConfirm, { name: targetLabel(x, t) }))
                    ) {
                      del.mutate(x.id);
                    }
                  }}
                />
                {logOpen === x.id && (
                  <tr>
                    <td colSpan={5}>
                      <DeliveryLog target={x} />
                    </td>
                  </tr>
                )}
              </Fragment>
            ))}
          </tbody>
        </table>
      )}
      <LineHelp />
      {editing && (
        <TargetDialog
          {...(editing === "new" ? {} : { target: editing })}
          onClose={() => {
            setEditing(null);
          }}
        />
      )}
    </section>
  );
}

function problemText(x: Target, t: Messages): string | undefined {
  switch (x.problem) {
    case "discontinued":
      return t.notifyPage.problemDiscontinued;
    case "unreadable":
      return t.notifyPage.problemUnreadable;
    case "smtp_off":
      return t.notifyPage.problemSmtpOff;
  }
  return undefined;
}

function TargetRow({
  target: x,
  logOpen,
  onToggleLog,
  onEdit,
  onDelete,
}: {
  target: Target;
  logOpen: boolean;
  onToggleLog: () => void;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const t = useT();
  const test = useTestTarget();
  const name = targetLabel(x, t);
  const problem = problemText(x, t);
  let result = "";
  if (test.data) {
    result = test.data.ok
      ? fmt(t.notifyPage.testOk, { status: test.data.status ?? 0 })
      : fmt(t.notifyPage.testFailed, {
          detail: test.data.detail ?? "HTTP " + String(test.data.status ?? 0),
        });
  } else if (test.error) {
    result = errorMessage(t, test.error);
  }
  return (
    <tr data-target={x.id}>
      <th scope="row">{name}</th>
      <td data-label={t.notifyPage.id}>
        <code>{x.id}</code>
      </td>
      <td data-label={t.notifyPage.method}>
        {serviceLabel(x.service, t)}
        {x.preset && x.preset !== "generic" && <span className={styles.badge}> {x.preset}</span>}
      </td>
      <td data-label={t.notifyPage.destination}>
        <code className={styles.code}>{x.paramMasked}</code>
        {!x.usable && (
          <p className={formStyles.error}>
            <span className={styles.warn}>{t.notifyPage.unusable}</span> {problem}
          </p>
        )}
      </td>
      <td data-label={t.notifyPage.actions}>
        <span className={styles.actions}>
          <button
            type="button"
            className="small"
            aria-label={fmt(t.notifyPage.testLabel, { name })}
            disabled={!x.usable || test.isPending}
            onClick={() => {
              test.mutate(x.id);
            }}
          >
            {test.isPending ? t.notifyPage.testing : t.notifyPage.test}
          </button>
          <button
            type="button"
            className="small"
            aria-label={fmt(t.notifyPage.logLabel, { name })}
            aria-expanded={logOpen}
            onClick={onToggleLog}
          >
            {t.notifyPage.log}
          </button>
          {x.service !== "LINE" && (
            <button
              type="button"
              className="small"
              aria-label={fmt(t.notifyPage.editLabel, { name })}
              onClick={onEdit}
            >
              {t.notifyPage.edit}
            </button>
          )}
          <button
            type="button"
            className="small"
            aria-label={fmt(t.notifyPage.removeLabel, { name })}
            onClick={onDelete}
          >
            {t.notifyPage.remove}
          </button>
        </span>
        <p
          role="status"
          aria-live="polite"
          className={test.data?.ok ? styles.ok : "error-text"}
          data-test-result={x.id}
        >
          {result}
        </p>
      </td>
    </tr>
  );
}

const kindKey = { test: "kindTest", alive: "kindAlive", data: "kindData" } as const;
const stateKey = { pending: "statePending", sent: "stateSent", failed: "stateFailed" } as const;

function DeliveryLog({ target }: { target: Target }) {
  const t = useT();
  const [locale] = useLocale();
  const log = useTargetLog(target.id, true);
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "medium" });
  if (log.isPending) {
    return <Loading />;
  }
  if (log.isError) {
    return <Alert>{errorMessage(t, log.error)}</Alert>;
  }
  if (log.data.length === 0) {
    return <p className="muted">{t.notifyPage.logEmpty}</p>;
  }
  return (
    <table
      className={styles.table}
      aria-label={fmt(t.notifyPage.logLabel, { name: targetLabel(target, t) })}
    >
      <thead>
        <tr>
          <th scope="col">{t.notifyPage.logTime}</th>
          <th scope="col">{t.notifyPage.logKind}</th>
          <th scope="col">{t.notifyPage.logState}</th>
          <th scope="col">{t.notifyPage.logAttempts}</th>
          <th scope="col">{t.notifyPage.logError}</th>
        </tr>
      </thead>
      <tbody>
        {log.data.map((e) => (
          <tr key={e.id} data-log-state={e.state}>
            <td data-label={t.notifyPage.logTime}>
              <time dateTime={e.created}>{dateFmt.format(new Date(e.created))}</time>
            </td>
            <td data-label={t.notifyPage.logKind}>
              {e.kind in kindKey ? t.notifyPage[kindKey[e.kind as keyof typeof kindKey]] : e.kind}
            </td>
            <td data-label={t.notifyPage.logState}>
              <span
                className={e.state === "sent" ? styles.ok : e.state === "failed" ? styles.late : ""}
              >
                {t.notifyPage[stateKey[e.state]]}
              </span>
            </td>
            <td data-label={t.notifyPage.logAttempts}>{e.attempts}</td>
            <td data-label={t.notifyPage.logError}>
              {e.state === "sent" ? "" : (e.lastError ?? "")}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function LineHelp() {
  const t = useT();
  return (
    <details className={styles.section}>
      <summary>{t.notifyPage.lineTitle}</summary>
      <p>{t.notifyPage.lineBody}</p>
      <p>
        <a href={lineDocs} target="_blank" rel="noopener noreferrer">
          {t.notifyPage.lineLink}
        </a>
      </p>
    </details>
  );
}

type Service = TargetInput["service"];
type Preset = NonNullable<TargetInput["preset"]>;

function TargetDialog({ target, onClose }: { target?: Target; onClose: () => void }) {
  const t = useT();
  const meta = useMeta();
  const save = useSaveTarget();
  const editing = target !== undefined;
  const [service, setService] = useState<Service>(
    target && target.service !== "LINE" ? target.service : "slack",
  );
  const [name, setName] = useState(target?.name ?? "");
  const [preset, setPreset] = useState<Preset>(target?.preset ?? "generic");
  const [param, setParam] = useState("");
  const [recipient, setRecipient] = useState("");
  const [secret, setSecret] = useState("");
  const codes = save.error instanceof ApiError ? save.error.fieldCodes() : {};
  const smtp = meta.data?.smtp === true;
  const services: Service[] = [
    "slack",
    "webhook",
    ...(smtp || service === "email" ? (["email"] as const) : []),
    "line",
  ];
  const paramLabel =
    service === "email"
      ? t.notifyPage.emailField
      : service === "line"
        ? t.notifyPage.tokenField
        : t.notifyPage.urlField;
  const paramHelp = [
    service === "slack" || service === "webhook"
      ? preset === "ntfy" && service === "webhook"
        ? t.notifyPage.ntfyHelp
        : t.notifyPage.urlHelp
      : "",
    service === "email" ? t.notifyPage.emailHelp : "",
    editing ? t.notifyPage.keepHelp : "",
  ]
    .filter(Boolean)
    .join(" ");

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    const body: TargetInput = { service, name: name.trim(), param: param.trim() };
    if (service === "webhook") {
      body.preset = preset;
      if (preset === "generic" && secret !== "") {
        body.secret = secret;
      }
    }
    if (service === "line" && recipient.trim() !== "") {
      body.recipient = recipient.trim();
    }
    if (editing) {
      const patch: TargetPatch = { name: body.name ?? "" };
      if (service === "webhook") {
        patch.preset = preset;
      }
      if (param.trim() !== "") {
        patch.param = param.trim();
      }
      if (body.recipient !== undefined) {
        patch.recipient = body.recipient;
      }
      if (body.secret !== undefined) {
        patch.secret = body.secret;
      }
      save.mutate({ id: target.id, body: patch }, { onSuccess: onClose });
      return;
    }
    save.mutate({ body }, { onSuccess: onClose });
  };

  return (
    <Modal title={editing ? t.notifyPage.dialogEdit : t.notifyPage.dialogAdd} onClose={onClose}>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        <Field label={t.notifyPage.serviceField} error={fieldMessage(t, "service", codes.service)}>
          {(p) => (
            <select
              {...p}
              value={service}
              disabled={editing}
              onChange={(e) => {
                setService(e.target.value as Service);
              }}
            >
              {services.map((s) => (
                <option key={s} value={s}>
                  {serviceLabel(s, t)}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field
          label={t.notifyPage.nameField}
          help={t.notifyPage.nameHelp}
          error={fieldMessage(t, "name", codes.name)}
        >
          {(p) => (
            <input
              {...p}
              type="text"
              maxLength={32}
              value={name}
              onChange={(e) => {
                setName(e.target.value);
              }}
            />
          )}
        </Field>
        {service === "webhook" && (
          <Field label={t.notifyPage.presetField} error={fieldMessage(t, "preset", codes.preset)}>
            {(p) => (
              <select
                {...p}
                value={preset}
                onChange={(e) => {
                  setPreset(e.target.value as Preset);
                }}
              >
                <option value="generic">{t.notifyPage.presetGeneric}</option>
                <option value="discord">{t.notifyPage.presetDiscord}</option>
                <option value="teams">{t.notifyPage.presetTeams}</option>
                <option value="ntfy">{t.notifyPage.presetNtfy}</option>
              </select>
            )}
          </Field>
        )}
        <Field
          label={paramLabel}
          {...(paramHelp ? { help: paramHelp } : {})}
          error={fieldMessage(t, "param", codes.param)}
        >
          {(p) => (
            <input
              {...p}
              type={service === "email" ? "email" : service === "line" ? "password" : "url"}
              autoComplete="off"
              maxLength={2048}
              value={param}
              onChange={(e) => {
                setParam(e.target.value);
              }}
            />
          )}
        </Field>
        {service === "line" && (
          <Field
            label={t.notifyPage.recipientField}
            help={t.notifyPage.recipientHelp + (editing ? " " + t.notifyPage.keepHelp : "")}
            error={fieldMessage(t, "recipient", codes.recipient)}
          >
            {(p) => (
              <input
                {...p}
                type="text"
                autoComplete="off"
                maxLength={128}
                value={recipient}
                onChange={(e) => {
                  setRecipient(e.target.value);
                }}
              />
            )}
          </Field>
        )}
        {service === "webhook" && preset === "generic" && (
          <Field
            label={t.notifyPage.secretField}
            help={t.notifyPage.secretHelp + (editing ? " " + t.notifyPage.keepHelp : "")}
            error={fieldMessage(t, "secret", codes.secret)}
          >
            {(p) => (
              <input
                {...p}
                type="password"
                autoComplete="off"
                maxLength={256}
                value={secret}
                onChange={(e) => {
                  setSecret(e.target.value);
                }}
              />
            )}
          </Field>
        )}
        {service === "line" && (
          <p className={["muted", styles.note].join(" ")}>{t.notifyPage.lineBody}</p>
        )}
        {save.error && !(save.error instanceof ApiError && save.error.errors.length > 0) && (
          <Alert>{errorMessage(t, save.error)}</Alert>
        )}
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={save.isPending}>
            {save.isPending ? t.notifyPage.saving : t.notifyPage.save}
          </button>
          <button type="button" onClick={onClose}>
            {t.notifyPage.cancel}
          </button>
        </div>
      </form>
    </Modal>
  );
}
