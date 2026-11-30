// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { ChartOption } from "./echarts";
import type { ChartData, ChartTheme } from "./types";

export interface LineOptions {
  smooth?: boolean;
}

/**
 * buildLineOption turns chart data into an ECharts option for a line chart
 * on a time axis (DESIGN 12.2 "line", "smooth"): one series per field in
 * its field colour, a right axis only when a series uses it, legend below,
 * times in the viewer's zone. Pure, so that it is unit-tested without a
 * canvas.
 */
export function buildLineOption(
  data: ChartData,
  theme: ChartTheme,
  opts: LineOptions = {},
): ChartOption {
  const right = data.series.some((s) => s.axis === 1);
  const axis = (position: "left" | "right") => ({
    type: "value" as const,
    position,
    scale: true,
    axisLabel: { color: theme.muted, hideOverlap: true },
    axisLine: { show: false },
    splitLine: { show: position === "left", lineStyle: { color: theme.grid } },
  });
  const many = data.series.reduce((n, s) => Math.max(n, s.points.length), 0) > 60;
  // One series needs no legend: the tile title names the field.
  const legend = data.series.length > 1;
  return {
    animation: false,
    color: data.series.map((s) => s.color),
    textStyle: { color: theme.text },
    // The bottom margin holds the time labels, and the legend below them.
    grid: { left: 8, right: right ? 8 : 16, top: 16, bottom: legend ? 56 : 28 },
    legend: {
      show: legend,
      bottom: 0,
      type: "scroll",
      textStyle: { color: theme.text },
      pageTextStyle: { color: theme.muted },
    },
    tooltip: {
      trigger: "axis",
      // richText: drawn on the canvas, so the CSP needs no inline styles.
      renderMode: "richText",
      backgroundColor: theme.surface,
      borderColor: theme.grid,
      textStyle: { color: theme.text },
    },
    xAxis: {
      type: "time",
      axisLabel: { color: theme.muted, hideOverlap: true },
      axisLine: { lineStyle: { color: theme.grid } },
      splitLine: { show: false },
    },
    yAxis: right ? [axis("left"), axis("right")] : [axis("left")],
    series: data.series.map((s) => ({
      type: "line" as const,
      id: s.key,
      name: s.name,
      yAxisIndex: right ? s.axis : 0,
      data: s.points.map(([t, v]) => [t, v]),
      color: s.color,
      showSymbol: !many,
      symbolSize: 5,
      smooth: opts.smooth ?? false,
      lineStyle: { width: 2 },
      emphasis: { focus: "series" as const },
    })),
  };
}
