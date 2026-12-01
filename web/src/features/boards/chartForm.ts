// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Pure state of the chart settings dialog (SPEC 2.7, 4.7). The dialog is
// drawn only from the option descriptors of charts/options.ts; this module
// reads stored options tolerantly (numbers, numeric strings, "" and null)
// and builds the request body.
import type { Schemas } from "../../api";
import {
  chartTypeSpec,
  chartTypeSpecs,
  type ChartTypeSpec,
  type OptionField,
} from "../charts/options";

type Chart = Schemas["Chart"];

export type FieldChoice = "none" | "0" | "1";

export interface ChartForm {
  /** key of chartTypeSpecs ("loc" and "photo" for those tiles) */
  type: string;
  channel: number | null;
  name: string;
  /** d1..d8 */
  fields: FieldChoice[];
  /** option inputs by key: text of number inputs, booleans, select values */
  values: Record<string, string | boolean>;
}

export interface FormProblem {
  /** "fields", "channel" or an option key */
  key: string;
  code:
    | "required"
    | "no_field"
    | "one_field"
    | "xy_fields"
    | "number"
    | "integer"
    | "range"
    | "not_above_min"
    | "negative_bound"
    | "incomplete_zone";
  min?: number;
  max?: number;
}

const fieldKeys = ["d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8"] as const;

/** specOf returns the type descriptor of a stored chart: the tile kind first, then the type. */
export function specOf(c: { infotype: string; type: string }): ChartTypeSpec {
  const byKind = c.infotype === "data" ? undefined : chartTypeSpec(c.infotype);
  const fallback = chartTypeSpecs[0];
  if (!fallback) {
    throw new Error("no chart types");
  }
  return byKind ?? chartTypeSpec(c.type) ?? fallback;
}

/** optionFields are the descriptors the dialog renders as options (the name has its own input). */
export function optionFields(spec: ChartTypeSpec): OptionField[] {
  return spec.options.filter((o) => o.key !== "name");
}

/**
 * The option groups of the settings dialog, in the order they are shown:
 * what is shown (count and date), the aggregation, the left axis (the X
 * axis of a scatter plot, the scale of a gauge), the right axis, the
 * colour bands of a gauge, keys the dialog does not know, and the
 * appearance (opacity and stacking order).
 */
export type OptionGroupId = "count" | "calc" | "axis0" | "axis1" | "zones" | "other" | "layer";

export interface OptionGroup {
  id: OptionGroupId;
  fields: OptionField[];
}

const groupOrder: readonly OptionGroupId[] = [
  "count",
  "calc",
  "axis0",
  "axis1",
  "zones",
  "other",
  "layer",
];

/** groupOf files an option key into its group of the dialog. */
export function groupOf(key: string): OptionGroupId {
  if (key === "n" || key === "datepick") {
    return "count";
  }
  if (key === "calc" || key === "calcrange") {
    return "calc";
  }
  if (/^v0(?:Min|Max|log)$/.test(key)) {
    return "axis0";
  }
  if (/^v1(?:Min|Max|log)$/.test(key)) {
    return "axis1";
  }
  if (/^[GYR](?:Min|Max)$/.test(key)) {
    return "zones";
  }
  if (key === "opacity" || key === "zindex") {
    return "layer";
  }
  return "other";
}

/** optionGroups are the non-empty option groups of a chart type, in dialog order. */
export function optionGroups(spec: ChartTypeSpec): OptionGroup[] {
  const fields = optionFields(spec);
  return groupOrder
    .map((id) => ({ id, fields: fields.filter((f) => groupOf(f.key) === id) }))
    .filter((g) => g.fields.length > 0);
}

function readNumber(v: unknown): string {
  if (typeof v === "number" && Number.isFinite(v)) {
    return String(v);
  }
  if (typeof v === "string" && v.trim() !== "" && Number.isFinite(Number(v))) {
    return v.trim();
  }
  return "";
}

/** readValue reads a stored option for its input (SPEC 2.7 tolerance). */
export function readValue(field: OptionField, v: unknown): string | boolean {
  switch (field.kind) {
    case "boolean":
      return v === true || v === "true";
    case "number":
      return readNumber(v);
    case "select": {
      const s = typeof v === "number" ? String(v) : typeof v === "string" ? v : "";
      if (field.key === "calcrange") {
        return field.choices.some((c) => c.value === s) ? s : "none";
      }
      return field.choices.some((c) => c.value === s) ? s : (field.choices[0]?.value ?? "");
    }
    case "text":
      return typeof v === "string" ? v : "";
  }
}

function readField(v: unknown): FieldChoice {
  if (v === "0" || v === 0) {
    return "0";
  }
  if (v === "1" || v === 1) {
    return "1";
  }
  return "none";
}

/** defaultFields is the first selection of a new chart: d1 (and d2 as y of a scatter chart). */
export function defaultFields(spec: ChartTypeSpec): FieldChoice[] {
  const f: FieldChoice[] = fieldKeys.map(() => "none");
  if (spec.fieldMode === "xy") {
    f[0] = "0";
    f[1] = "1";
  } else if (spec.fieldMode !== "none" && spec.fieldMode !== "boxplot") {
    f[0] = "0";
  }
  return f;
}

/** newForm is the state of the add-chart wizard for a type. */
export function newForm(type: string, channel: number | null): ChartForm {
  const spec = chartTypeSpec(type) ?? specOf({ infotype: "data", type });
  const values: Record<string, string | boolean> = {};
  for (const o of optionFields(spec)) {
    values[o.key] = readValue(o, undefined);
  }
  return { type: spec.type, channel, name: "", fields: defaultFields(spec), values };
}

/** formOf is the dialog state of a stored chart. */
export function formOf(c: Chart): ChartForm {
  const spec = specOf(c);
  const values: Record<string, string | boolean> = {};
  for (const o of optionFields(spec)) {
    values[o.key] = readValue(o, c.options[o.key]);
  }
  return {
    type: spec.type,
    channel: c.channel,
    name: c.name,
    fields: fieldKeys.map((k) => readField(c.options[k])),
    values,
  };
}

/**
 * retype switches the dialog to another chart type: values of options the
 * new type shares are kept, the field selection is adapted to its mode.
 */
export function retype(f: ChartForm, type: string): ChartForm {
  const spec = chartTypeSpec(type);
  if (!spec) {
    return f;
  }
  const values: Record<string, string | boolean> = {};
  for (const o of optionFields(spec)) {
    values[o.key] = o.key in f.values ? (f.values[o.key] ?? "") : readValue(o, undefined);
  }
  let fields = [...f.fields];
  const shown = fields.filter((x) => x !== "none").length;
  switch (spec.fieldMode) {
    case "onoff":
    case "single":
      fields = fields.map((x) => (x === "none" ? "none" : "0"));
      if (spec.fieldMode === "single" && shown > 1) {
        const first = fields.indexOf("0");
        fields = fields.map((_, i) => (i === first ? "0" : "none"));
      }
      break;
    case "xy":
      if (
        fields.filter((x) => x === "0").length !== 1 ||
        fields.filter((x) => x === "1").length !== 1
      ) {
        fields = defaultFields(spec);
      }
      break;
  }
  if (shown === 0 && spec.fieldMode !== "boxplot" && spec.fieldMode !== "none") {
    fields = defaultFields(spec);
  }
  return { ...f, type: spec.type, fields, values };
}

function numberOf(s: string | boolean | undefined): number | null {
  if (typeof s !== "string" || s.trim() === "") {
    return null;
  }
  const n = Number(s);
  return Number.isFinite(n) ? n : NaN;
}

/**
 * pointCap is the largest point count n a chart may have: the n descriptor's
 * maximum (6000), and no more than read.max_rows, the most rows one tile
 * read returns (the server applies the same cap).
 */
export function pointCap(field: { max?: number }, maxRows: number): number {
  return Math.min(field.max ?? maxRows, maxRows);
}

/** validateForm applies the rules of SPEC 4.7 (the server checks them again). */
export function validateForm(f: ChartForm, maxRows: number): FormProblem[] {
  const spec = chartTypeSpec(f.type);
  const out: FormProblem[] = [];
  if (!spec) {
    return [{ key: "type", code: "required" }];
  }
  if (f.channel === null) {
    out.push({ key: "channel", code: "required" });
  }
  const x = f.fields.filter((v) => v === "0").length;
  const y = f.fields.filter((v) => v === "1").length;
  switch (spec.fieldMode) {
    case "axes":
      if (x + y === 0) {
        out.push({ key: "fields", code: "no_field" });
      }
      break;
    case "onoff":
      if (x + y === 0 && spec.type !== "list") {
        out.push({ key: "fields", code: "no_field" });
      }
      break;
    case "single":
      if (x + y !== 1) {
        out.push({ key: "fields", code: "one_field" });
      }
      break;
    case "xy":
      if (x !== 1 || y !== 1) {
        out.push({ key: "fields", code: "xy_fields" });
      }
      break;
  }
  const num = (k: string) => numberOf(f.values[k]);
  for (const o of optionFields(spec)) {
    if (o.kind !== "number") {
      continue;
    }
    const v = num(o.key);
    if (v === null) {
      continue;
    }
    const max = o.key === "n" ? pointCap(o, maxRows) : o.max;
    if (Number.isNaN(v)) {
      out.push({ key: o.key, code: "number" });
    } else if ((o.step === 1 || o.key === "n") && !Number.isInteger(v)) {
      out.push({ key: o.key, code: "integer" });
    } else if ((o.min !== undefined && v < o.min) || (max !== undefined && v > max)) {
      out.push({
        key: o.key,
        code: "range",
        ...(o.min !== undefined ? { min: o.min } : {}),
        ...(max !== undefined ? { max } : {}),
      });
    }
  }
  const has = (k: string) => optionFields(spec).some((o) => o.key === k);
  for (const axis of ["v0", "v1"]) {
    const lo = num(axis + "Min");
    const hi = num(axis + "Max");
    if (
      has(axis + "Max") &&
      lo !== null &&
      hi !== null &&
      !Number.isNaN(lo) &&
      !Number.isNaN(hi) &&
      hi <= lo
    ) {
      out.push({ key: axis + "Max", code: "not_above_min" });
    }
    if (has(axis + "log") && f.values[axis + "log"] === true && ((lo ?? 0) < 0 || (hi ?? 0) < 0)) {
      out.push({ key: axis + "log", code: "negative_bound" });
    }
  }
  for (const z of ["G", "Y", "R"]) {
    if (!has(z + "Max")) {
      continue;
    }
    const lo = num(z + "Min");
    const hi = num(z + "Max");
    if ((lo === null) !== (hi === null)) {
      out.push({ key: z + "Max", code: "incomplete_zone" });
    } else if (lo !== null && hi !== null && hi <= lo) {
      out.push({ key: z + "Max", code: "not_above_min" });
    }
  }
  return out;
}

/** optionsBody builds the option object of the request from the dialog state. */
export function optionsBody(f: ChartForm): Record<string, unknown> {
  const spec = chartTypeSpec(f.type);
  const out: Record<string, unknown> = {};
  if (!spec) {
    return out;
  }
  if (spec.fieldMode !== "none" && spec.fieldMode !== "boxplot") {
    fieldKeys.forEach((k, i) => {
      out[k] = f.fields[i] ?? "none";
    });
  }
  for (const o of optionFields(spec)) {
    const v = f.values[o.key];
    switch (o.kind) {
      case "number": {
        const n = numberOf(v);
        out[o.key] = n ?? "";
        break;
      }
      case "boolean":
        out[o.key] = v === true;
        break;
      case "select":
        out[o.key] = typeof v === "string" ? v : "";
        break;
      case "text":
        out[o.key] = typeof v === "string" ? v : "";
        break;
    }
  }
  return out;
}

/** chartBody is the body of POST /boards/{id}/charts or PATCH /charts/{id}. */
export function chartBody(f: ChartForm, create: boolean): Schemas["ChartInput"] {
  const spec = chartTypeSpec(f.type);
  const body: Schemas["ChartInput"] = { name: f.name, options: optionsBody(f) };
  if (f.channel !== null) {
    body.channel = f.channel;
  }
  if (spec?.infotype === "data") {
    body.type = spec.type;
  }
  if (create && spec) {
    body.infotype = spec.infotype;
  }
  return body;
}
