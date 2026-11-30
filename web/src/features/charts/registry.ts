// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { ChartOption } from "./echarts";
import { buildLineOption } from "./line";
import type { ChartData, ChartTheme } from "./types";

/**
 * chartKinds maps a chart type (SPEC 2.7 "type") to its option builder.
 * Later packages add their types here; a type without an entry is not
 * drawable yet (the tile says so instead of failing).
 */
export const chartKinds = {
  line: (data: ChartData, theme: ChartTheme): ChartOption => buildLineOption(data, theme),
  smooth: (data: ChartData, theme: ChartTheme): ChartOption =>
    buildLineOption(data, theme, { smooth: true }),
} as const;

export type ChartKind = keyof typeof chartKinds;

export function isChartKind(type: string): type is ChartKind {
  return Object.hasOwn(chartKinds, type);
}
