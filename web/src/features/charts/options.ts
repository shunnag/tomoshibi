// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

/**
 * Chart option contract (orchestrator-owned, M3).
 *
 * The board editor renders the chart settings dialog only from these
 * descriptors; the chart package implements the drawing. Both sides import
 * this file, so it must stay free of UI and ECharts code. Option keys are the
 * stored chart members of SPEC 2.7 (d1..d8, n, datepick, calc, calcrange,
 * v0Min/v0Max/v0log, v1Min/v1Max/v1log, GMin..RMax, opacity, zindex).
 * Changing a key or removing a descriptor is a contract change: ask the
 * orchestrator. Adding descriptors for a new chart type is allowed.
 */

/** How the per-field selector (d1..d8) works for a chart type. */
export type FieldMode =
  /** each field: "none" | "0" (left axis) | "1" (right axis) */
  | "axes"
  /** each field: "none" | "0" (shown) */
  | "onoff"
  /** exactly one field "0" (x) and one field "1" (y) */
  | "xy"
  /** exactly one field "0": the value that colours the markers */
  | "single"
  /** fixed mapping d1 = min, d2 = Q1, d3 = median, d4 = Q3, d5 = max */
  | "boxplot"
  /** the tile shows no field data (location and photo tiles) */
  | "none";

export type OptionField =
  | {
      key: string;
      kind: "number";
      labelKey: string;
      min?: number;
      max?: number;
      step?: number;
      optional?: boolean;
    }
  | { key: string; kind: "boolean"; labelKey: string }
  | {
      key: string;
      kind: "select";
      labelKey: string;
      choices: readonly { value: string; labelKey: string }[];
    }
  | { key: string; kind: "text"; labelKey: string; maxLength: number };

export interface ChartTypeSpec {
  /** stored chart "type" ("loc" and "photo" are the infotype tiles) */
  type: string;
  /** stored "infotype" */
  infotype: "data" | "loc" | "photo";
  /** i18n key of the type name shown in the type picker */
  labelKey: string;
  fieldMode: FieldMode;
  /** whether the tile pages by count (n, skip) and can switch to a date (datepick) */
  paging: boolean;
  options: readonly OptionField[];
}

const name: OptionField = { key: "name", kind: "text", labelKey: "chartOpt.name", maxLength: 32 };
const n: OptionField = {
  key: "n",
  kind: "number",
  labelKey: "chartOpt.n",
  min: 1,
  max: 6000,
  step: 1,
};
const datepick: OptionField = { key: "datepick", kind: "boolean", labelKey: "chartOpt.datepick" };
const calc: OptionField = {
  key: "calc",
  kind: "select",
  labelKey: "chartOpt.calc",
  choices: [
    { value: "none", labelKey: "chartOpt.calc.none" },
    { value: "average", labelKey: "chartOpt.calc.average" },
    { value: "sum", labelKey: "chartOpt.calc.sum" },
  ],
};
const calcrange: OptionField = {
  key: "calcrange",
  kind: "select",
  labelKey: "chartOpt.calcrange",
  choices: ["10", "15", "20", "30", "60"].map((m) => ({
    value: m,
    labelKey: `chartOpt.calcrange.${m}`,
  })),
};
const axis = (i: 0 | 1): OptionField[] => [
  { key: `v${i}Min`, kind: "number", labelKey: `chartOpt.v${i}Min`, optional: true },
  { key: `v${i}Max`, kind: "number", labelKey: `chartOpt.v${i}Max`, optional: true },
  { key: `v${i}log`, kind: "boolean", labelKey: `chartOpt.v${i}log` },
];
const zones: OptionField[] = ["G", "Y", "R"].flatMap((z) => [
  {
    key: `${z}Min`,
    kind: "number",
    labelKey: `chartOpt.${z}Min`,
    min: 0,
    max: 100,
    optional: true,
  },
  {
    key: `${z}Max`,
    kind: "number",
    labelKey: `chartOpt.${z}Max`,
    min: 0,
    max: 100,
    optional: true,
  },
]);
const layer: OptionField[] = [
  {
    key: "opacity",
    kind: "number",
    labelKey: "chartOpt.opacity",
    min: 0,
    max: 1,
    step: 0.1,
    optional: true,
  },
  {
    key: "zindex",
    kind: "number",
    labelKey: "chartOpt.zindex",
    min: 0,
    max: 99,
    step: 1,
    optional: true,
  },
];
const timeSeries = (type: string): ChartTypeSpec => ({
  type,
  infotype: "data",
  labelKey: `chartType.${type}`,
  fieldMode: "axes",
  paging: true,
  options: [name, n, datepick, calc, calcrange, ...axis(0), ...axis(1), ...layer],
});

/** chartTypeSpecs lists every chart type of SPEC 4.7 in picker order. */
export const chartTypeSpecs: readonly ChartTypeSpec[] = [
  timeSeries("line"),
  timeSeries("smooth"),
  timeSeries("column"),
  timeSeries("stackedcolumn"),
  {
    type: "scatter",
    infotype: "data",
    labelKey: "chartType.scatter",
    fieldMode: "xy",
    paging: true,
    options: [name, n, datepick, ...axis(0), ...axis(1), ...layer],
  },
  {
    type: "map",
    infotype: "data",
    labelKey: "chartType.map",
    fieldMode: "single",
    paging: true,
    options: [name, n, datepick, ...layer],
  },
  {
    type: "timeline",
    infotype: "data",
    labelKey: "chartType.timeline",
    fieldMode: "onoff",
    paging: true,
    options: [name, n, datepick, ...layer],
  },
  {
    type: "gauge",
    infotype: "data",
    labelKey: "chartType.gauge",
    fieldMode: "onoff",
    paging: false,
    options: [
      name,
      { key: "v0Min", kind: "number", labelKey: "chartOpt.v0Min", optional: true },
      { key: "v0Max", kind: "number", labelKey: "chartOpt.v0Max", optional: true },
      ...zones,
      ...layer,
    ],
  },
  {
    type: "bar",
    infotype: "data",
    labelKey: "chartType.bar",
    fieldMode: "onoff",
    paging: false,
    options: [
      name,
      { key: "v0Min", kind: "number", labelKey: "chartOpt.v0Min", optional: true },
      { key: "v0Max", kind: "number", labelKey: "chartOpt.v0Max", optional: true },
      ...layer,
    ],
  },
  {
    type: "number",
    infotype: "data",
    labelKey: "chartType.number",
    fieldMode: "onoff",
    paging: false,
    options: [name, ...layer],
  },
  {
    type: "list",
    infotype: "data",
    labelKey: "chartType.list",
    fieldMode: "onoff",
    paging: true,
    options: [name, n, datepick, ...layer],
  },
  {
    type: "state",
    infotype: "data",
    labelKey: "chartType.state",
    fieldMode: "onoff",
    paging: true,
    options: [name, n, datepick, ...layer],
  },
  {
    type: "boxplot",
    infotype: "data",
    labelKey: "chartType.boxplot",
    fieldMode: "boxplot",
    paging: true,
    options: [
      name,
      n,
      datepick,
      { key: "v0Min", kind: "number", labelKey: "chartOpt.v0Min", optional: true },
      { key: "v0Max", kind: "number", labelKey: "chartOpt.v0Max", optional: true },
      ...layer,
    ],
  },
  {
    type: "loc",
    infotype: "loc",
    labelKey: "chartType.loc",
    fieldMode: "none",
    paging: false,
    options: [name, ...layer],
  },
  {
    type: "photo",
    infotype: "photo",
    labelKey: "chartType.photo",
    fieldMode: "none",
    paging: false,
    options: [name, ...layer],
  },
];

export function chartTypeSpec(type: string): ChartTypeSpec | undefined {
  return chartTypeSpecs.find((s) => s.type === type);
}
