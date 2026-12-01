// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// From a stored chart and the answer of GET /charts/{id}/data to ChartData
// (README.md "Board tiles"). Typed on the API schema only, so that the
// board and the samples page use the same conversion.
import type { Schemas } from "../../api";
import type { Theme } from "../../app/theme";
import { chartTypeSpec, type FieldMode } from "./options";
import { fieldColor } from "./palette";
import type { AxisRange, ChartData, ChartRow, GaugeZone, SeriesInput } from "./types";

/** ChartSource is what the conversion needs of a stored chart. */
export interface ChartSource {
  type: string;
  infotype?: string;
  options: Readonly<Record<string, unknown>>;
  fields?: readonly { name: string; color: string }[];
}

export type Series = Schemas["Series"];

/**
 * chartKindOf is the kind that draws a chart: the location and photo
 * tiles by their infotype (their stored type is not a data chart type),
 * every other chart by its type.
 */
export function chartKindOf(c: { type: string; infotype?: string }): string {
  if (c.infotype === "loc" || c.infotype === "photo") {
    return c.infotype;
  }
  return c.type;
}

/** num reads an option that may be a number, a numeric string, "" or null (SPEC 2.7). */
export function num(v: unknown): number | undefined {
  if (typeof v === "number") {
    return Number.isFinite(v) ? v : undefined;
  }
  if (typeof v === "string" && v.trim() !== "") {
    const n = Number(v);
    return Number.isFinite(n) ? n : undefined;
  }
  return undefined;
}

function bool(v: unknown): boolean {
  return v === true || v === "true" || v === 1 || v === "1";
}

/** fieldModeOf is the field selector of a chart type ("axes" for unknown types). */
export function fieldModeOf(type: string): FieldMode {
  return chartTypeSpec(type)?.fieldMode ?? "axes";
}

/**
 * shownFields lists the fields a chart draws with their axis: d1..d8 set
 * to "0" or "1" (numbers accepted), or the fixed d1..d5 of a box plot.
 */
export function shownFields(c: ChartSource): { n: number; axis: 0 | 1 }[] {
  const mode = fieldModeOf(chartKindOf(c));
  if (mode === "none") {
    return [];
  }
  if (mode === "boxplot") {
    return [1, 2, 3, 4, 5].map((n) => ({ n, axis: 0 as const }));
  }
  const out: { n: number; axis: 0 | 1 }[] = [];
  for (let n = 1; n <= 8; n++) {
    const v = c.options["d" + String(n)];
    if (v === "0" || v === "1" || v === 0 || v === 1) {
      const axis = v === "1" || v === 1 ? 1 : 0;
      out.push({ n, axis: mode === "axes" || mode === "xy" ? axis : 0 });
    }
  }
  return out;
}

/** axisRanges reads v0Min/v0Max/v0log (left, x) and v1Min/v1Max/v1log (right, y). */
export function axisRanges(o: Readonly<Record<string, unknown>>): {
  left: AxisRange;
  right: AxisRange;
} {
  const range = (i: 0 | 1): AxisRange => {
    const r: AxisRange = {};
    const min = num(o["v" + String(i) + "Min"]);
    const max = num(o["v" + String(i) + "Max"]);
    // Both given: max must exceed min, else neither applies (SPEC 4.7).
    if (min !== undefined && (max === undefined || max > min)) {
      r.min = min;
    }
    if (max !== undefined && (min === undefined || max > min)) {
      r.max = max;
    }
    if (bool(o["v" + String(i) + "log"])) {
      r.log = true;
    }
    return r;
  };
  return { left: range(0), right: range(1) };
}

/** gaugeZones reads the green, yellow and red zones (percent); incomplete zones are left out. */
export function gaugeZones(o: Readonly<Record<string, unknown>>): GaugeZone[] {
  const out: GaugeZone[] = [];
  for (const [k, color] of [
    ["G", "green"],
    ["Y", "yellow"],
    ["R", "red"],
  ] as const) {
    const from = num(o[k + "Min"]);
    const to = num(o[k + "Max"]);
    if (from !== undefined && to !== undefined && to > from) {
      out.push({ color, from, to });
    }
  }
  return out;
}

const aggregatable = new Set(["line", "smooth", "column", "stackedcolumn", "scatter"]);

/**
 * aggregation returns the stored aggregation of a chart (SPEC 4.7: active
 * only when both the function and the bucket are set, for the time-series
 * and scatter types), or undefined.
 */
export function aggregation(
  c: ChartSource,
): { bucketMin: number; agg: "average" | "sum" } | undefined {
  if (!aggregatable.has(c.type)) {
    return undefined;
  }
  const agg = c.options.calc;
  const bucket = num(c.options.calcrange);
  if (
    (agg === "average" || agg === "sum") &&
    bucket !== undefined &&
    [10, 15, 20, 30, 60].includes(bucket)
  ) {
    return { bucketMin: bucket, agg };
  }
  return undefined;
}

/**
 * SeriesParams are the query parameters a tile adds to its data read
 * (GET /charts/{id}/data) besides n, skip, date and after_seq.
 */
export interface SeriesParams {
  bucket_min?: 10 | 15 | 20 | 30 | 60;
  agg?: "average" | "sum";
  fields?: string;
  tz?: string;
}

/**
 * seriesParams returns what a chart's data read must ask for: the viewer's
 * zone (day reads and aggregation buckets follow it), the stored
 * aggregation, and every field for the types that show whole rows (map
 * popups and heat colours, scatter tooltips). An aggregated read cannot be polled with
 * after_seq: poll without the aggregation and read the window again when
 * rows arrive.
 */
export function seriesParams(c: ChartSource, tz: string): SeriesParams {
  const out: SeriesParams = { tz };
  const a = aggregation(c);
  if (a) {
    out.bucket_min = a.bucketMin as SeriesParams["bucket_min"];
    out.agg = a.agg;
  }
  // Map popups and scatter tooltips show every value of a row.
  if (chartKindOf(c) === "map" || (c.type === "scatter" && !a)) {
    out.fields = "1,2,3,4,5,6,7,8";
  }
  return out;
}

function rowOf(p: Schemas["Point"]): ChartRow {
  const r: ChartRow = { ts: p.ts, seq: p.seq, values: p.values };
  if (p.location?.length === 2) {
    r.location = [p.location[0] ?? 0, p.location[1] ?? 0];
  }
  if (p.comment) {
    r.comment = p.comment;
  }
  if (p.hidden) {
    r.hidden = true;
  }
  return r;
}

export interface ToChartDataOptions {
  /** The effective theme (field colour 12 is drawn light on dark). */
  theme: Theme;
  /** Label of field n (1..8): the field name, or dN. */
  fieldName: (n: number) => string;
  /** List charts of the owner: how a row edit is saved. */
  edit?: ChartData["edit"];
}

/**
 * toChartData converts a chart and its data read into ChartData: one series
 * per shown field (rows or aggregation buckets, oldest first, hidden rows
 * left out), axis bounds, comments (not on aggregated data), gauge zones,
 * timeline thresholds, whole rows for the list and the map, and the
 * location or photo of those tiles.
 */
export function toChartData(
  c: ChartSource,
  s: Series | undefined,
  o: ToChartDataOptions,
): ChartData {
  const kind = chartKindOf(c);
  const rows = [...(s?.rows ?? [])].reverse().map(rowOf); // oldest first
  const visible = rows.filter((r) => !r.hidden);
  const buckets = s?.buckets ?? [];
  const aggregated =
    buckets.length > 0 || (s !== undefined && aggregation(c) !== undefined && rows.length === 0);
  const series: SeriesInput[] = shownFields(c).map((f) => {
    const key = "d" + String(f.n);
    const points: [number, number][] = aggregated
      ? buckets.flatMap((b) => {
          const v = b.values[key];
          const ts = b.ts;
          return typeof v === "number" && Number.isFinite(v) ? [[ts, v] as [number, number]] : [];
        })
      : visible.flatMap((r) => {
          const v = r.values[key];
          return v === undefined ? [] : [[r.ts, v] as [number, number]];
        });
    const si: SeriesInput = {
      key,
      name: o.fieldName(f.n),
      color: fieldColor(c.fields?.[f.n - 1]?.color, f.n, o.theme),
      axis: f.axis,
      points,
    };
    const th = s?.thresholds?.[key];
    if (kind === "timeline") {
      si.threshold = typeof th === "number" ? th : 0.5;
    }
    return si;
  });
  const data: ChartData = { series, axes: axisRanges(c.options) };
  const agg = aggregation(c);
  if (aggregated && agg) {
    data.bucketMin = agg.bucketMin;
  } else {
    data.comments = visible.flatMap((r) => (r.comment ? [[r.ts, r.comment] as const] : []));
  }
  switch (kind) {
    case "gauge":
      data.zones = gaugeZones(c.options);
      break;
    case "scatter":
      if (!aggregated) {
        data.rows = visible;
        data.fields = Array.from({ length: 8 }, (_, i) => ({
          name: o.fieldName(i + 1),
          color: fieldColor(c.fields?.[i]?.color, i + 1, o.theme),
        }));
      }
      break;
    case "list":
    case "map":
      data.rows = kind === "list" ? rows : visible;
      data.fields = Array.from({ length: 8 }, (_, i) => ({
        name: o.fieldName(i + 1),
        color: fieldColor(c.fields?.[i]?.color, i + 1, o.theme),
      }));
      if (series[0]) {
        data.heatField = series[0].key;
      }
      break;
    case "loc": {
      const l = s?.location;
      data.location = l?.length === 2 ? [l[0] ?? 0, l[1] ?? 0] : null;
      break;
    }
    case "photo":
      data.photo = s?.photo ?? "";
      break;
  }
  if (o.edit && kind === "list") {
    data.edit = o.edit;
  }
  return data;
}
