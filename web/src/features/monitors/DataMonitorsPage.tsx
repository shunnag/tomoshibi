// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useId, useState, type SubmitEvent } from "react";
import { ApiError } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import { targetLabel, useTargets, type Target } from "../notify/hooks";
import {
  channelLabel,
  fieldName,
  ruleSummary,
  useDeleteRule,
  useMonitors,
  useSaveRule,
  type ChannelMonitors,
  type DataMonitor,
} from "./hooks";
import { Modal } from "./Modal";
import { MonitorTabs, NoTargetsNote, TargetSelect } from "./parts";
import styles from "./ui.module.css";

const calcs = ["avg", "min", "max", "sum"] as const;
const evals = ["lt", "gt", "le", "ge", "eq", "ne", "in", "out"] as const;
const calcKey = { avg: "calcAvg", min: "calcMin", max: "calcMax", sum: "calcSum" } as const;
const evalKey = {
  lt: "evalLt",
  gt: "evalGt",
  le: "evalLe",
  ge: "evalGe",
  eq: "evalEq",
  ne: "evalNe",
  in: "evalIn",
  out: "evalOut",
} as const;

/**
 * DataMonitorsPage is the data monitor page (SPEC 4.11): per channel its
 * rules with the switch, field, N, aggregate, condition, values and
 * target; configured channels first.
 */
export function DataMonitorsPage() {
  const t = useT();
  useDocumentTitle(t.dataMonitors.title);
  const monitors = useMonitors();
  const targets = useTargets();
  const save = useSaveRule();
  const del = useDeleteRule();
  const [editing, setEditing] = useState<{ channel: ChannelMonitors; rule?: DataMonitor } | null>(
    null,
  );
  const channels = [...(monitors.data ?? [])].sort(
    (a, b) => Number(b.data.length > 0) - Number(a.data.length > 0) || a.channel - b.channel,
  );
  const targetName = (id: number | null | undefined) => {
    const x = targets.data?.find((v) => v.id === id);
    return x ? targetLabel(x, t) : t.monitorForm.noTarget;
  };
  const error = save.error ?? del.error;
  // A switch shows the requested state at once, until the change is saved.
  const [requested, setRequested] = useState<Record<string, boolean>>({});
  const switching = (ch: number, index: number): boolean | undefined =>
    requested[String(ch) + "/" + String(index)];
  const toggle = (ch: number, index: number, active: boolean) => {
    const key = String(ch) + "/" + String(index);
    setRequested((r) => ({ ...r, [key]: active }));
    save.mutate(
      { ch, index, body: { active } },
      {
        onSettled: () => {
          setRequested((r) => Object.fromEntries(Object.entries(r).filter(([k]) => k !== key)));
        },
      },
    );
  };

  return (
    <section>
      <div className={styles.head}>
        <h1>{t.dataMonitors.title}</h1>
      </div>
      <MonitorTabs />
      <p className="muted">{t.dataMonitors.lead}</p>
      <NoTargetsNote targets={targets.data} />
      {error && !editing && <Alert>{errorMessage(t, error)}</Alert>}
      {monitors.isPending && <Loading />}
      {monitors.isError && <Alert>{errorMessage(t, monitors.error)}</Alert>}
      {monitors.data?.length === 0 && <p>{t.dataMonitors.empty}</p>}
      {channels.map((c) => {
        const name = channelLabel(c, t);
        return (
          <section key={c.channel} className={styles.section} data-channel={c.channel}>
            <div className={styles.head}>
              <h2>{name}</h2>
              <button
                type="button"
                className="small"
                aria-label={fmt(t.dataMonitors.addLabel, { name })}
                onClick={() => {
                  setEditing({ channel: c });
                }}
              >
                {t.dataMonitors.add}
              </button>
            </div>
            {c.data.length === 0 ? (
              <p className="muted">{t.dataMonitors.noRules}</p>
            ) : (
              <table className={styles.table}>
                <caption className="visually-hidden">
                  {fmt(t.dataMonitors.caption, { name })}
                </caption>
                <thead>
                  <tr>
                    <th scope="col">{t.dataMonitors.rule}</th>
                    <th scope="col">{t.dataMonitors.target}</th>
                    <th scope="col">{t.dataMonitors.state}</th>
                    <th scope="col">{t.dataMonitors.actions}</th>
                  </tr>
                </thead>
                <tbody>
                  {c.data.map((r) => {
                    const n = r.index + 1;
                    return (
                      <tr key={r.index} data-rule={r.index}>
                        <th scope="row">{ruleSummary(r, c.fields, t)}</th>
                        <td data-label={t.dataMonitors.target}>{targetName(r.notify)}</td>
                        <td data-label={t.dataMonitors.state}>
                          <label className={styles.switch}>
                            <input
                              type="checkbox"
                              role="switch"
                              checked={switching(c.channel, r.index) ?? r.active}
                              aria-checked={switching(c.channel, r.index) ?? r.active}
                              aria-label={fmt(t.dataMonitors.switchLabel, { name, n })}
                              disabled={save.isPending}
                              onChange={(e) => {
                                toggle(c.channel, r.index, e.target.checked);
                              }}
                            />
                            <span className={r.active && r.notified ? styles.warn : styles.badge}>
                              {!r.active
                                ? t.dataMonitors.stateOff
                                : r.notified
                                  ? t.dataMonitors.stateFired
                                  : t.dataMonitors.stateWatching}
                            </span>
                          </label>
                        </td>
                        <td data-label={t.dataMonitors.actions}>
                          <span className={styles.actions}>
                            <button
                              type="button"
                              className="small"
                              aria-label={fmt(t.dataMonitors.editLabel, { name, n })}
                              onClick={() => {
                                setEditing({ channel: c, rule: r });
                              }}
                            >
                              {t.dataMonitors.edit}
                            </button>
                            <button
                              type="button"
                              className="small"
                              aria-label={fmt(t.dataMonitors.removeLabel, { name, n })}
                              disabled={del.isPending}
                              onClick={() => {
                                if (
                                  window.confirm(fmt(t.dataMonitors.removeConfirm, { name, n }))
                                ) {
                                  del.mutate({ ch: c.channel, index: r.index });
                                }
                              }}
                            >
                              {t.dataMonitors.remove}
                            </button>
                          </span>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </section>
        );
      })}
      {editing && (
        <RuleDialog
          channel={editing.channel}
          {...(editing.rule ? { rule: editing.rule } : {})}
          targets={targets.data ?? []}
          onClose={() => {
            setEditing(null);
            save.reset();
          }}
        />
      )}
    </section>
  );
}

function RuleDialog({
  channel,
  rule,
  targets,
  onClose,
}: {
  channel: ChannelMonitors;
  rule?: DataMonitor;
  targets: readonly Target[];
  onClose: () => void;
}) {
  const t = useT();
  const save = useSaveRule();
  const [field, setField] = useState(rule?.field ?? "d1");
  const [num, setNum] = useState(String(rule?.num ?? 1));
  const [calc, setCalc] = useState<DataMonitor["calc"]>(rule?.calc ?? "avg");
  const [cond, setCond] = useState<DataMonitor["eval"]>(rule?.eval ?? "gt");
  const [val1, setVal1] = useState(rule ? String(rule.val1) : "");
  const [val2, setVal2] = useState(
    rule && (rule.eval === "in" || rule.eval === "out") ? String(rule.val2) : "",
  );
  const [notify, setNotify] = useState<number | null>(
    rule ? (rule.notify ?? null) : (targets.find((x) => x.usable)?.id ?? null),
  );
  const [active, setActive] = useState(rule ? rule.active : true);
  const targetId = useId();
  const range = cond === "in" || cond === "out";
  const codes = save.error instanceof ApiError ? save.error.fieldCodes() : {};
  const name = channelLabel(channel, t);
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    save.mutate(
      {
        ch: channel.channel,
        ...(rule ? { index: rule.index } : {}),
        body: {
          field,
          num: num.trim(),
          calc,
          eval: cond,
          val1: val1.trim(),
          ...(range ? { val2: val2.trim() } : {}),
          notify: notify ?? "",
          active,
        },
      },
      { onSuccess: onClose },
    );
  };
  return (
    <Modal
      title={fmt(rule ? t.dataMonitors.dialogEdit : t.dataMonitors.dialogAdd, { name })}
      onClose={onClose}
    >
      <form className={formStyles.form} onSubmit={submit} noValidate>
        <Field label={t.dataMonitors.fieldField} error={fieldMessage(t, "field", codes.field)}>
          {(p) => (
            <select
              {...p}
              value={field}
              onChange={(e) => {
                setField(e.target.value);
              }}
            >
              {[1, 2, 3, 4, 5, 6, 7, 8].map((n) => (
                <option key={n} value={"d" + String(n)}>
                  {fieldName(channel.fields, "d" + String(n))}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field
          label={t.dataMonitors.numField}
          help={t.dataMonitors.numHelp}
          error={fieldMessage(t, "num", codes.num)}
        >
          {(p) => (
            <input
              {...p}
              type="number"
              min={1}
              max={10}
              inputMode="numeric"
              value={num}
              onChange={(e) => {
                setNum(e.target.value);
              }}
            />
          )}
        </Field>
        <Field label={t.dataMonitors.calcField} error={fieldMessage(t, "calc", codes.calc)}>
          {(p) => (
            <select
              {...p}
              value={calc}
              onChange={(e) => {
                setCalc(e.target.value as DataMonitor["calc"]);
              }}
            >
              {calcs.map((c) => (
                <option key={c} value={c}>
                  {t.dataMonitors[calcKey[c]]}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t.dataMonitors.evalField} error={fieldMessage(t, "eval", codes.eval)}>
          {(p) => (
            <select
              {...p}
              value={cond}
              onChange={(e) => {
                setCond(e.target.value as DataMonitor["eval"]);
              }}
            >
              {evals.map((v) => (
                <option key={v} value={v}>
                  {t.dataMonitors[evalKey[v]]}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t.dataMonitors.val1Field} error={fieldMessage(t, "val1", codes.val1)}>
          {(p) => (
            <input
              {...p}
              type="text"
              inputMode="decimal"
              value={val1}
              onChange={(e) => {
                setVal1(e.target.value);
              }}
            />
          )}
        </Field>
        {range && (
          <Field
            label={t.dataMonitors.val2Field}
            help={t.dataMonitors.val2Help}
            error={fieldMessage(t, "val2", codes.val2)}
          >
            {(p) => (
              <input
                {...p}
                type="text"
                inputMode="decimal"
                value={val2}
                onChange={(e) => {
                  setVal2(e.target.value);
                }}
              />
            )}
          </Field>
        )}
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
          {t.dataMonitors.activeField}
        </label>
        {save.error && !(save.error instanceof ApiError && save.error.errors.length > 0) && (
          <Alert>{errorMessage(t, save.error)}</Alert>
        )}
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={save.isPending}>
            {save.isPending ? t.monitorForm.saving : t.monitorForm.save}
          </button>
          <button type="button" onClick={onClose}>
            {t.monitorForm.cancel}
          </button>
        </div>
      </form>
    </Modal>
  );
}
