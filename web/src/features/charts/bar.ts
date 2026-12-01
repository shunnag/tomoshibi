// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { BarSeriesOption } from "echarts/charts";
import type { ChartOption } from "./echarts";
import { formatValue } from "./format";
import { latest } from "./latest";
import { valueAxis } from "./timeseries";
import type { ChartData, ChartTheme } from "./types";

/**
 * buildBarOption draws the bar of current values (SPEC 4.7 bar): one bar
 * per field with its latest value, in the field colour, the value printed
 * on the bar, no legend; v0Min/v0Max bound the value axis.
 */
export function buildBarOption(data: ChartData, theme: ChartTheme): ChartOption {
  const series: BarSeriesOption = {
    type: "bar",
    barMaxWidth: 72,
    data: data.series.map((s) => {
      const l = latest(s);
      return { value: l?.value ?? null, name: s.name, itemStyle: { color: s.color } };
    }),
    label: {
      show: true,
      position: "top",
      color: theme.text,
      fontWeight: 600,
      formatter: (p: { value?: unknown }) => formatValue(p.value as number),
    },
  };
  return {
    animation: false,
    textStyle: { color: theme.text },
    grid: { left: 8, right: 16, top: 24, bottom: 28 },
    tooltip: {
      trigger: "item",
      renderMode: "richText",
      backgroundColor: theme.surface,
      borderColor: theme.grid,
      textStyle: { color: theme.text },
    },
    xAxis: {
      type: "category",
      data: data.series.map((s) => s.name),
      axisLabel: { color: theme.text, interval: 0, hideOverlap: true },
      axisLine: { lineStyle: { color: theme.grid } },
      axisTick: { show: false },
    },
    yAxis: valueAxis(theme, data.axes?.left, { zeroBased: true }),
    series: [series],
  };
}
