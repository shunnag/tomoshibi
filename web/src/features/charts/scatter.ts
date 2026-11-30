// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { ScatterSeriesOption } from "echarts/charts";
import type { ChartOption } from "./echarts";
import { formatDateTime, formatValue } from "./format";
import { symbolLimit, valueAxis } from "./timeseries";
import type { ChartData, ChartTheme } from "./types";

/**
 * scatterPoints pairs the x field (axis 0) and the y field (axis 1) of the
 * same rows: [x, y, epoch ms], oldest first.
 */
export function scatterPoints(data: ChartData): [number, number, number][] {
  const xs = data.series.find((s) => s.axis === 0);
  const ys = data.series.find((s) => s.axis === 1);
  if (!xs || !ys) {
    return [];
  }
  const yAt = new Map(ys.points.map(([t, v]) => [t, v]));
  return xs.points.flatMap(([t, x]) => {
    const y = yAt.get(t);
    return y === undefined ? [] : [[x, y, t] as [number, number, number]];
  });
}

/**
 * buildScatterOption draws a scatter chart (SPEC 4.7): x is the field
 * marked "0", y the field marked "1", v0* bound x and v1* bound y; no
 * legend; the tooltip shows the local time and both values; comments are
 * not shown.
 */
export function buildScatterOption(data: ChartData, theme: ChartTheme): ChartOption {
  const xs = data.series.find((s) => s.axis === 0);
  const ys = data.series.find((s) => s.axis === 1);
  const pts = scatterPoints(data);
  const name = (s: typeof xs) => s?.name ?? "";
  const series: ScatterSeriesOption = {
    type: "scatter",
    name: name(ys),
    data: pts.filter(
      ([x, y]) =>
        (data.axes?.left?.log !== true || x > 0) && (data.axes?.right?.log !== true || y > 0),
    ),
    color: ys?.color ?? xs?.color ?? theme.text,
    symbolSize: pts.length > symbolLimit * 5 ? 4 : 7,
    itemStyle: { opacity: 0.8 },
  };
  return {
    animation: false,
    textStyle: { color: theme.text },
    grid: { left: 8, right: 16, top: 24, bottom: 36 },
    tooltip: {
      trigger: "item",
      renderMode: "richText",
      backgroundColor: theme.surface,
      borderColor: theme.grid,
      textStyle: { color: theme.text },
      formatter: (params: unknown) => {
        const v = (params as { value?: unknown }).value;
        if (!Array.isArray(v)) {
          return "";
        }
        const [x, y, t] = v as [number, number, number];
        return [
          formatDateTime(t),
          name(xs) + ": " + formatValue(x),
          name(ys) + ": " + formatValue(y),
        ].join("\n");
      },
    },
    xAxis: {
      ...valueAxis(theme, data.axes?.left, { name: name(xs), grid: false }),
      nameLocation: "middle",
      nameGap: 22,
    },
    yAxis: valueAxis(theme, data.axes?.right, { name: name(ys) }),
    series: [series],
  };
}
