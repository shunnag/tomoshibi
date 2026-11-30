// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { buildBarOption } from "./bar";
import { buildBoxplotOption } from "./boxplot";
import type { ChartOption } from "./echarts";
import { buildRowsOption } from "./rows";
import { buildScatterOption } from "./scatter";
import { buildTimeSeriesOption } from "./timeseries";
import type { ChartData, ChartTheme } from "./types";

type Builder = (data: ChartData, theme: ChartTheme) => ChartOption;

/**
 * chartKinds maps the chart types drawn as one ECharts canvas (SPEC 2.7
 * "type") to their option builder.
 */
export const chartKinds = {
  line: (data, theme) => buildTimeSeriesOption(data, theme, "line"),
  smooth: (data, theme) => buildTimeSeriesOption(data, theme, "smooth"),
  column: (data, theme) => buildTimeSeriesOption(data, theme, "column"),
  stackedcolumn: (data, theme) => buildTimeSeriesOption(data, theme, "stackedcolumn"),
  scatter: (data, theme) => buildScatterOption(data, theme),
  timeline: (data, theme) => buildRowsOption(data, theme, "timeline"),
  state: (data, theme) => buildRowsOption(data, theme, "state"),
  bar: (data, theme) => buildBarOption(data, theme),
  boxplot: (data, theme) => buildBoxplotOption(data, theme),
} as const satisfies Record<string, Builder>;

/**
 * tileKinds are drawn by their own components (README.md): one gauge per
 * field, the number tiles, the list, and the map, location and photo
 * tiles of features/map.
 */
export const tileKinds = ["gauge", "number", "list", "map", "loc", "photo"] as const;

export type EChartKind = keyof typeof chartKinds;
export type TileKind = (typeof tileKinds)[number];
export type ChartKind = EChartKind | TileKind;

export function isEChartKind(type: string): type is EChartKind {
  return Object.hasOwn(chartKinds, type);
}

/** isChartKind reports whether a chart type (or a tile kind) can be drawn. */
export function isChartKind(type: string): type is ChartKind {
  return isEChartKind(type) || (tileKinds as readonly string[]).includes(type);
}
