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
  /** 0 = left axis, 1 = right axis. */
  axis: 0 | 1;
  /** [epoch ms, value] pairs, oldest first. */
  points: readonly (readonly [number, number])[];
}

/** ChartData is the input of every chart kind. */
export interface ChartData {
  series: readonly SeriesInput[];
}
