// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { ChartOption } from "./echarts";
import { buildTimeSeriesOption } from "./timeseries";
import type { ChartData, ChartTheme } from "./types";

export interface LineOptions {
  smooth?: boolean;
}

/**
 * buildLineOption turns chart data into an ECharts option for a line chart
 * on a time axis (DESIGN 12.2 "line", "smooth"). It is the line case of
 * buildTimeSeriesOption (timeseries.ts), kept for its callers.
 */
export function buildLineOption(
  data: ChartData,
  theme: ChartTheme,
  opts: LineOptions = {},
): ChartOption {
  return buildTimeSeriesOption(data, theme, opts.smooth ? "smooth" : "line");
}
