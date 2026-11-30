// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQueries } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState, type SubmitEvent } from "react";
import { ApiError, call } from "../../api";
import { formStyles } from "../../app/forms";
import { fmt, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { useMeta, useSession } from "../auth/hooks";
import {
  chartTypeSpec,
  chartTypeSpecs,
  type ChartTypeSpec,
  type OptionField,
} from "../charts/options";
import { channelKeys, useChannels, type Channel } from "../channels/hooks";
import {
  chartBody,
  formOf,
  newForm,
  optionGroups,
  retype,
  validateForm,
  type ChartForm,
  type FieldChoice,
  type FormProblem,
  pointCap,
  type OptionGroupId,
} from "./chartForm";
import { useSaveChart } from "./hooks";
import { chartLabel } from "../charts/labels";
import type { Chart } from "./layout";
import styles from "./ChartDialog.module.css";

export type ChartDialogMode =
  { kind: "create"; left: number; top: number; width: number } | { kind: "edit"; chart: Chart };

const fieldNumbers = [1, 2, 3, 4, 5, 6, 7, 8] as const;

function channelLabel(t: Messages, c: Channel): string {
  return fmt(t.chartDialog.channelOption, {
    name: c.name || fmt(t.channels.untitled, { id: c.id }),
    id: c.id,
  });
}

/**
 * groupLegend names an option group: the axes of a scatter plot are its X
 * and Y axes, and a type with one axis only (gauge, bar, box plot) has a
 * scale rather than a left axis.
 */
function groupLegend(t: Messages, spec: ChartTypeSpec, id: OptionGroupId): string {
  const g = t.chartDialog.groups;
  const twoAxes = spec.options.some((o) => o.key.startsWith("v1"));
  switch (id) {
    case "axis0":
      return spec.fieldMode === "xy" ? g.axisX : twoAxes ? g.axis0 : g.scale;
    case "axis1":
      return spec.fieldMode === "xy" ? g.axisY : g.axis1;
    default:
      return g[id];
  }
}

/** shortLabel is the label of an axis option inside its group (the legend names the axis). */
function shortLabel(t: Messages, key: string): string | undefined {
  const m = /^v[01](Min|Max|log)$/.exec(key);
  switch (m?.[1]) {
    case "Min":
      return t.chartDialog.axisMin;
    case "Max":
      return t.chartDialog.axisMax;
    case "log":
      return t.chartDialog.axisLog;
  }
  return undefined;
}

/** problemText words one problem of the dialog. */
function problemText(t: Messages, spec: ChartTypeSpec | undefined, p: FormProblem): string {
  const opt = spec?.options.find((o) => o.key === p.key);
  const label = opt
    ? chartLabel(t, opt.labelKey)
    : p.key === "channel"
      ? t.chartDialog.channel
      : t.chartDialog.fields;
  const d = t.chartDialog.problem;
  switch (p.code) {
    case "required":
      return fmt(d.required, { label });
    case "no_field":
      return d.noField;
    case "one_field":
      return d.oneField;
    case "xy_fields":
      return d.xyFields;
    case "number":
      return fmt(d.number, { label });
    case "integer":
      return fmt(d.integer, { label });
    case "range":
      return fmt(d.range, { label, min: p.min ?? "", max: p.max ?? "" });
    case "not_above_min":
      return fmt(d.notAboveMin, { label });
    case "negative_bound":
      return fmt(d.negativeBound, { label });
    case "incomplete_zone":
      return fmt(d.incompleteZone, { label });
  }
}

/** serverProblems words the field errors of a refused request. */
function serverProblems(t: Messages, spec: ChartTypeSpec | undefined, err: unknown): string[] {
  if (!(err instanceof ApiError)) {
    return [t.errors.generic];
  }
  if (err.code === "quota_exceeded") {
    return [fmt(t.errors.quota, { max: err.max ?? 0 })];
  }
  if (err.errors.length === 0) {
    return [err.code === "invalid_input" ? t.errors.invalid : t.errors.generic];
  }
  return err.errors.map((e) => {
    const key = (e.field ?? "").replace(/^options\//, "");
    const opt = spec?.options.find((o) => o.key === key);
    const label = opt
      ? chartLabel(t, opt.labelKey)
      : key === "channel"
        ? t.chartDialog.channel
        : /^d[1-8]$/.test(key)
          ? t.chartDialog.fields
          : key;
    return fmt(t.chartDialog.problem.server, { label, message: e.message ?? e.code });
  });
}

/**
 * ChartDialog is the add-chart wizard (step 1: channel and type; step 2:
 * name, fields and options) and the settings dialog of a tile. It is drawn
 * from the option descriptors of the chart contract (charts/options.ts).
 */
/**
 * BoardOwner describes the board being edited: a chart may only use
 * channels of the board's owner. For an administrator editing another
 * user's board, channels are the owner's channels the board already shows
 * (its own channel and those of its tiles), read one by one; the
 * administrator's channel list does not apply.
 */
export interface BoardOwner {
  id: number;
  name: string;
  channels: readonly number[];
}

/**
 * useDialogChannels returns the channels the dialog offers: the user's
 * own list, or, on another user's board, the owner's channels known from
 * the board.
 */
function useDialogChannels(owner: BoardOwner | undefined) {
  const session = useSession();
  const me = session.data?.kind === "full" ? session.data.user?.id : undefined;
  const foreign = owner !== undefined && me !== undefined && owner.id !== me;
  const mine = useChannels();
  const theirs = useQueries({
    queries: (foreign ? owner.channels : []).map((ch) => ({
      queryKey: channelKeys.one(ch),
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        call("get", "/channels/{ch}", { path: { ch }, signal }),
    })),
  });
  if (!foreign) {
    return { foreign: false, data: mine.data, pending: mine.isPending };
  }
  return {
    foreign: true,
    data: theirs.flatMap((q) => (q.data ? [q.data] : [])),
    pending: theirs.some((q) => q.isPending),
  };
}

export function ChartDialog({
  board,
  owner,
  mode,
  onSaved,
  onClose,
}: {
  board: number;
  owner?: BoardOwner;
  mode: ChartDialogMode;
  onSaved: (c: Chart) => void;
  onClose: () => void;
}) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const channels = useDialogChannels(owner);
  const meta = useMeta();
  const save = useSaveChart(board);
  const maxRows = meta.data?.limits?.readMaxRows ?? 3000;
  const create = mode.kind === "create";
  const [step, setStep] = useState<1 | 2>(create ? 1 : 2);
  const [draft, setForm] = useState<ChartForm>(() =>
    mode.kind === "edit" ? formOf(mode.chart) : newForm("line", null),
  );
  const [problems, setProblems] = useState<string[]>([]);
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) {
      d.showModal();
    }
  }, []);
  // A new chart starts on the first channel.
  const first = channels.data?.[0]?.id ?? null;
  const form: ChartForm = draft.channel === null && create ? { ...draft, channel: first } : draft;

  const spec = chartTypeSpec(form.type);
  const channel = channels.data?.find((c) => c.id === form.channel);
  const infotype = spec?.infotype ?? "data";
  const types =
    mode.kind === "edit"
      ? chartTypeSpecs.filter(
          (s) => s.infotype === (mode.chart.infotype === "data" ? "data" : mode.chart.infotype),
        )
      : chartTypeSpecs;
  const needsLocation = infotype === "loc" && channel !== undefined && !channel.location;
  const needsPhoto = infotype === "photo" && channel !== undefined && !channel.photo;
  const fieldName = (n: number): string => {
    const name =
      channel?.fields[n - 1]?.name ??
      (mode.kind === "edit" ? mode.chart.fields?.[n - 1]?.name : "");
    return name ? fmt(t.chartDialog.fieldNamed, { name, n }) : "d" + String(n);
  };
  const setField = (i: number, v: FieldChoice) => {
    setForm((f) => ({ ...f, fields: f.fields.map((x, k) => (k === i ? v : x)) }));
  };
  const setValue = (key: string, v: string | boolean) => {
    setForm((f) => ({ ...f, values: { ...f.values, [key]: v } }));
  };

  const next = () => {
    if (form.channel === null) {
      setProblems([fmt(t.chartDialog.problem.required, { label: t.chartDialog.channel })]);
      return;
    }
    if (needsLocation || needsPhoto) {
      return;
    }
    setProblems([]);
    setStep(2);
  };
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (step === 1) {
      next();
      return;
    }
    const found = validateForm(form, maxRows);
    if (found.length > 0) {
      setProblems(found.map((p) => problemText(t, spec, p)));
      return;
    }
    setProblems([]);
    const body = chartBody(form, create);
    if (mode.kind === "create") {
      body.left = mode.left;
      body.top = mode.top;
      body.width = mode.width;
    }
    save.mutate(mode.kind === "edit" ? { id: mode.chart.id, body } : { body }, {
      onSuccess: (c) => {
        onSaved(c);
      },
      onError: (err) => {
        setProblems(serverProblems(t, spec, err));
      },
    });
  };

  return (
    <dialog ref={ref} aria-labelledby={titleId} onClose={onClose} className={styles.dialog}>
      <form className={styles.form} onSubmit={submit} noValidate>
        <h2 id={titleId} className={styles.title}>
          {create ? t.chartDialog.addTitle : t.chartDialog.editTitle}
        </h2>
        {create && <p className="muted">{fmt(t.chartDialog.step, { n: step })}</p>}
        {(step === 1 || !create) && (
          <>
            <div className={formStyles.field}>
              <label htmlFor={titleId + "-ch"}>{t.chartDialog.channel}</label>
              {channels.foreign && (
                <p className="muted" data-testid="foreign-owner">
                  {fmt(t.chartDialog.foreignOwner, {
                    name:
                      owner === undefined || owner.name === ""
                        ? String(owner?.id ?? "")
                        : owner.name,
                  })}
                </p>
              )}
              {!channels.pending && channels.data?.length === 0 ? (
                <p className="error-text">
                  {channels.foreign ? t.chartDialog.foreignNoChannels : t.chartDialog.noChannels}
                </p>
              ) : (
                <select
                  id={titleId + "-ch"}
                  value={form.channel ?? ""}
                  onChange={(e) => {
                    const v = Number.parseInt(e.target.value, 10);
                    setForm({ ...form, channel: Number.isInteger(v) ? v : null });
                  }}
                >
                  {form.channel !== null && !channel && (
                    <option value={form.channel}>
                      {fmt(t.chartDialog.channelOption, {
                        name: t.chartDialog.otherChannel,
                        id: form.channel,
                      })}
                    </option>
                  )}
                  {channels.data?.map((c) => (
                    <option key={c.id} value={c.id}>
                      {channelLabel(t, c)}
                    </option>
                  ))}
                </select>
              )}
            </div>
            <fieldset className={formStyles.fieldset}>
              <legend className={formStyles.legend}>{t.chartDialog.type}</legend>
              <div className={styles.types}>
                {types.map((s) => (
                  <label key={s.type} className={styles.typeChoice}>
                    <input
                      type="radio"
                      name="chart-type"
                      value={s.type}
                      checked={form.type === s.type}
                      onChange={() => {
                        setForm(retype(form, s.type));
                      }}
                    />
                    {chartLabel(t, s.labelKey)}
                  </label>
                ))}
              </div>
              {!create && infotype !== "data" && (
                <p className={formStyles.help}>{t.chartDialog.typeFixed}</p>
              )}
            </fieldset>
            {needsLocation && (
              <p role="alert" className="error-text">
                {t.chartDialog.needsLocation}
              </p>
            )}
            {needsPhoto && (
              <p role="alert" className="error-text">
                {t.chartDialog.needsPhoto}
              </p>
            )}
          </>
        )}
        {step === 2 && spec && (
          <>
            <div className={formStyles.field}>
              <label htmlFor={titleId + "-name"}>{chartLabel(t, "chartOpt.name")}</label>
              <input
                id={titleId + "-name"}
                type="text"
                maxLength={32}
                value={form.name}
                aria-describedby={titleId + "-name-help"}
                onChange={(e) => {
                  setForm((f) => ({ ...f, name: e.target.value }));
                }}
              />
              <p id={titleId + "-name-help"} className={formStyles.help}>
                {t.chartDialog.nameHelp}
              </p>
            </div>
            <FieldsSection
              spec={spec}
              fields={form.fields}
              fieldName={fieldName}
              setField={setField}
              setFields={(fields) => {
                setForm((f) => ({ ...f, fields }));
              }}
            />
            {optionGroups(spec).map((g) => (
              <fieldset key={g.id} className={formStyles.fieldset} data-group={g.id}>
                <legend className={formStyles.legend}>{groupLegend(t, spec, g.id)}</legend>
                <div className={styles.options}>
                  {g.fields.map((o) => (
                    <OptionInput
                      key={o.key}
                      field={o}
                      label={shortLabel(t, o.key)}
                      value={form.values[o.key]}
                      disabled={
                        (o.key === "n" && form.values.datepick === true) ||
                        (o.key === "calcrange" && form.values.calc === "none")
                      }
                      maxRows={maxRows}
                      onChange={(v) => {
                        setValue(o.key, v);
                      }}
                    />
                  ))}
                </div>
              </fieldset>
            ))}
          </>
        )}
        {problems.length > 0 && (
          <div role="alert" className={styles.problems}>
            <p>{t.chartDialog.problems}</p>
            <ul>
              {problems.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          </div>
        )}
        <div className={formStyles.actions}>
          {create && step === 1 ? (
            <button type="submit" className="primary" disabled={needsLocation || needsPhoto}>
              {t.chartDialog.next}
            </button>
          ) : (
            <>
              {create && (
                <button
                  type="button"
                  onClick={() => {
                    setStep(1);
                  }}
                >
                  {t.chartDialog.back}
                </button>
              )}
              <button
                type="submit"
                className="primary"
                disabled={save.isPending || needsLocation || needsPhoto}
              >
                {save.isPending
                  ? t.chartDialog.saving
                  : create
                    ? t.chartDialog.add
                    : t.chartDialog.save}
              </button>
            </>
          )}
          <button type="button" onClick={onClose}>
            {t.chartDialog.cancel}
          </button>
        </div>
      </form>
    </dialog>
  );
}

function FieldsSection({
  spec,
  fields,
  fieldName,
  setField,
  setFields,
}: {
  spec: ChartTypeSpec;
  fields: FieldChoice[];
  fieldName: (n: number) => string;
  setField: (i: number, v: FieldChoice) => void;
  setFields: (f: FieldChoice[]) => void;
}) {
  const t = useT();
  const id = useId();
  const d = t.chartDialog;
  if (spec.fieldMode === "none") {
    return null;
  }
  if (spec.fieldMode === "boxplot") {
    return <p className={formStyles.help}>{d.boxplotFields}</p>;
  }
  const pick = (want: "0" | "1", other: "0" | "1") => {
    const i = fields.indexOf(want);
    return (
      <div className={formStyles.field}>
        <label htmlFor={id + want}>
          {want === "0" ? (spec.fieldMode === "xy" ? d.fieldX : d.fieldSingle) : d.fieldY}
        </label>
        <select
          id={id + want}
          value={i < 0 ? "" : String(i)}
          onChange={(e) => {
            const k = Number.parseInt(e.target.value, 10);
            setFields(
              fields.map((x, j) => {
                if (j === k) {
                  return want;
                }
                if (x === want) {
                  return "none";
                }
                return spec.fieldMode === "single" ? "none" : x === other ? other : "none";
              }),
            );
          }}
        >
          {i < 0 && <option value="">{d.fieldChoose}</option>}
          {fieldNumbers.map((n) => (
            <option key={n} value={n - 1}>
              {fieldName(n)}
            </option>
          ))}
        </select>
      </div>
    );
  };
  return (
    <fieldset className={formStyles.fieldset}>
      <legend className={formStyles.legend}>{d.fields}</legend>
      {spec.fieldMode === "axes" && (
        <div className={styles.fieldGrid}>
          {fieldNumbers.map((n) => (
            <label key={n} className={styles.fieldRow}>
              <span>{fieldName(n)}</span>
              <select
                value={fields[n - 1] ?? "none"}
                onChange={(e) => {
                  setField(n - 1, e.target.value as FieldChoice);
                }}
              >
                <option value="none">{d.fieldNone}</option>
                <option value="0">{d.fieldLeft}</option>
                <option value="1">{d.fieldRight}</option>
              </select>
            </label>
          ))}
        </div>
      )}
      {spec.fieldMode === "onoff" && (
        <div className={styles.fieldGrid}>
          {fieldNumbers.map((n) => (
            <label key={n} className={formStyles.choice}>
              <input
                type="checkbox"
                checked={(fields[n - 1] ?? "none") !== "none"}
                onChange={(e) => {
                  setField(n - 1, e.target.checked ? "0" : "none");
                }}
              />
              {fieldName(n)}
            </label>
          ))}
        </div>
      )}
      {spec.fieldMode === "xy" && (
        <div className={styles.options}>
          {pick("0", "1")}
          {pick("1", "0")}
        </div>
      )}
      {spec.fieldMode === "single" && pick("0", "1")}
      {spec.type === "list" && <p className={formStyles.help}>{d.listFields}</p>}
    </fieldset>
  );
}

/**
 * PointsHint states the largest point count of a chart (read.max_rows, at
 * most 6000) and warns when the value exceeds it: such a chart shows only
 * the newest points.
 */
export function PointsHint({ id, value, max }: { id: string; value: string; max: number }) {
  const t = useT();
  const n = Number(value);
  const over = value.trim() !== "" && Number.isFinite(n) && n > max;
  return (
    <>
      <span id={id} className="muted">
        {fmt(t.chartDialog.nHint, { max })}
      </span>
      {over && (
        <span className="error-text" role="status">
          {fmt(t.chartDialog.nOverCap, { n: value.trim(), max })}
        </span>
      )}
    </>
  );
}

function OptionInput({
  field,
  label: shown,
  value,
  disabled,
  maxRows,
  onChange,
}: {
  field: OptionField;
  /** label shown instead of the option's own (inside a group that names the axis) */
  label?: string;
  value: string | boolean | undefined;
  disabled: boolean;
  maxRows: number;
  onChange: (v: string | boolean) => void;
}) {
  const t = useT();
  const id = useId();
  const label = shown ?? chartLabel(t, field.labelKey);
  switch (field.kind) {
    case "boolean":
      return (
        <label className={formStyles.choice}>
          <input
            type="checkbox"
            checked={value === true}
            disabled={disabled}
            onChange={(e) => {
              onChange(e.target.checked);
            }}
          />
          {label}
        </label>
      );
    case "number": {
      const points = field.key === "n";
      const max = points ? pointCap(field, maxRows) : field.max;
      return (
        <div className={formStyles.field}>
          <label htmlFor={id}>{label}</label>
          <input
            id={id}
            type="number"
            inputMode="decimal"
            step={field.step ?? "any"}
            min={field.min}
            max={max}
            placeholder={points ? "300" : t.chartDialog.blankAuto}
            disabled={disabled}
            value={typeof value === "string" ? value : ""}
            aria-describedby={points ? id + "-hint" : undefined}
            onChange={(e) => {
              onChange(e.target.value);
            }}
          />
          {points && (
            <PointsHint
              id={id + "-hint"}
              value={typeof value === "string" ? value : ""}
              max={max ?? maxRows}
            />
          )}
        </div>
      );
    }
    case "select":
      return (
        <div className={formStyles.field}>
          <label htmlFor={id}>{label}</label>
          <select
            id={id}
            value={typeof value === "string" ? value : ""}
            disabled={disabled}
            onChange={(e) => {
              onChange(e.target.value);
            }}
          >
            {field.key === "calcrange" && (
              <option value="none">{t.chartDialog.calcrangeNone}</option>
            )}
            {field.choices.map((c) => (
              <option key={c.value} value={c.value}>
                {chartLabel(t, c.labelKey)}
              </option>
            ))}
          </select>
        </div>
      );
    case "text":
      return (
        <div className={formStyles.field}>
          <label htmlFor={id}>{label}</label>
          <input
            id={id}
            type="text"
            maxLength={field.maxLength}
            disabled={disabled}
            value={typeof value === "string" ? value : ""}
            onChange={(e) => {
              onChange(e.target.value);
            }}
          />
        </div>
      );
  }
}
