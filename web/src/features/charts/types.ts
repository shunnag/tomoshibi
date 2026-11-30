// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
/** ChartTheme is the chrome colours a builder uses (from CSS custom properties). */
export interface ChartTheme {
  /** The effective theme (field colour 12 is drawn light on dark). */
  mode: "light" | "dark";
  text: string;
  muted: string;
  grid: string;
  surface: string;
}

/** SeriesInput is one data field of a chart. */
export interface SeriesInput {
  /** Stable key, e.g. "d1". */
  key: string;
  /** Legend and tooltip label (the field name, or dN). */
  name: string;
  /** CSS colour (from the field palette). */
  color: string;
  /** 0 = left axis, 1 = right axis; scatter: 0 = x, 1 = y. */
  axis: 0 | 1;
  /** [epoch ms, value] pairs, oldest first. */
  points: readonly (readonly [number, number])[];
  /** Timeline: the on/off threshold of the field (default 0.5). */
  threshold?: number;
}

/** AxisRange is the stored min/max/log of an axis (v0* or v1*). */
export interface AxisRange {
  min?: number;
  max?: number;
  log?: boolean;
}

/** GaugeZone is a coloured arc of a gauge, in percent of its range. */
export interface GaugeZone {
  color: "green" | "yellow" | "red";
  from: number;
  to: number;
}

/** ChartRow is one stored row, for the types that show whole rows. */
export interface ChartRow {
  ts: number;
  seq: number;
  values: Readonly<Partial<Record<string, number>>>;
  /** [lng, lat] */
  location?: readonly [number, number];
  comment?: string;
  hidden?: boolean;
}

/** FieldLabel is the name and colour of one channel field d1..d8. */
export interface FieldLabel {
  name: string;
  color: string;
}

/**
 * ChartData is the input of every chart kind. Only series is required:
 * every kind draws something sensible from series alone (README.md), and
 * the optional members add what a kind needs besides.
 */
export interface ChartData {
  series: readonly SeriesInput[];
  /** Axis bounds: left/x (v0*) and right/y (v1*); gauge, bar and boxplot use left. */
  axes?: { left?: AxisRange; right?: AxisRange };
  /** Comments marked on the lowest-numbered series: [epoch ms, text], oldest first. */
  comments?: readonly (readonly [number, string])[];
  /** Aggregation bucket in minutes when the points are buckets (no comments). */
  bucketMin?: number;
  /** Gauge zones in percent of the range. */
  zones?: readonly GaugeZone[];
  /** Whole rows, oldest first (list, map, scatter tooltips). */
  rows?: readonly ChartRow[];
  /** Labels of the eight fields d1..d8 (list, map popups, scatter tooltips). */
  fields?: readonly FieldLabel[];
  /** Map: the field whose value colours the markers ("d3"). */
  heatField?: string;
  /** Location tile: the channel location [lng, lat]; null = unset. */
  location?: readonly [number, number] | null;
  /** Photo tile: the channel photo link as stored ("" = unset). */
  photo?: string;
  /** List: how the owner's edits of a row are saved (absent = read-only list). */
  edit?: RowEditor;
}

/** RowPatch is an edit of one row from the list (PATCH point). */
export interface RowPatch {
  comment?: string;
  hidden?: boolean;
}

/** RowEditor saves list edits; it rejects when the edit failed. */
export interface RowEditor {
  save: (row: ChartRow, patch: RowPatch) => Promise<void>;
}
