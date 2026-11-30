// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { BoxplotSeriesOption } from "echarts/charts";
import type { ChartOption } from "./echarts";
import { formatDate, formatValue } from "./format";
import { valueAxis } from "./timeseries";
import type { ChartData, ChartTheme } from "./types";

/** BoxLabels names the five values in the tooltip. */
export interface BoxLabels {
  min: string;
  q1: string;
  median: string;
  q3: string;
  max: string;
}

const defaultLabels: BoxLabels = { min: "min", q1: "Q1", median: "median", q3: "Q3", max: "max" };

/**
 * boxes returns one box per row that has all of d1..d5 (minimum, first
 * quartile, median, third quartile, maximum; SPEC 4.7 boxplot): [time,
 * [min, Q1, median, Q3, max]], oldest first. The service computes no
 * statistics.
 */
export function boxes(data: ChartData): [number, [number, number, number, number, number]][] {
  const by = ["d1", "d2", "d3", "d4", "d5"].map(
    (k) => new Map(data.series.find((s) => s.key === k)?.points.map(([t, v]) => [t, v]) ?? []),
  );
  const first = by[0];
  if (!first) {
    return [];
  }
  const out: [number, [number, number, number, number, number]][] = [];
  for (const t of first.keys()) {
    const v = by.map((m) => m.get(t));
    if (v.every((x) => x !== undefined)) {
      out.push([t, v as [number, number, number, number, number]]);
    }
  }
  return out.sort((a, b) => a[0] - b[0]);
}

/**
 * buildBoxplotOption draws a box plot (SPEC 4.7): each row is one box, the
 * x axis labelled by date, v0Min/v0Max bound the value axis, comments
 * marked above their box.
 */
export function buildBoxplotOption(
  data: ChartData,
  theme: ChartTheme,
  labels: BoxLabels = defaultLabels,
): ChartOption {
  const items = boxes(data);
  const color =
    data.series.find((s) => s.key === "d3")?.color ?? data.series[0]?.color ?? theme.text;
  const fill = /^#[0-9a-f]{6}$/i.test(color) ? color + "40" : color;
  const comments = new Map((data.comments ?? []).map(([t, text]) => [t, text]));
  const marks = items.flatMap(([t, v], i) => {
    const text = comments.get(t);
    return text ? [{ name: text, coord: [i, v[4]], value: text }] : [];
  });
  const series: BoxplotSeriesOption = {
    type: "boxplot",
    data: items.map(([, v]) => v),
    boxWidth: [6, 40],
    itemStyle: { color: fill, borderColor: color, borderWidth: 1.5 },
    ...(marks.length > 0
      ? {
          markPoint: {
            symbol: "pin",
            symbolSize: 22,
            label: { show: false },
            itemStyle: { color, borderColor: theme.surface, borderWidth: 1 },
            data: marks,
          },
        }
      : {}),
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
      formatter: (params: unknown) => {
        const p = params as { componentType?: string; name?: string; dataIndex?: number };
        if (p.componentType === "markPoint") {
          return "✎ " + (p.name ?? "");
        }
        const box = items[p.dataIndex ?? -1];
        if (!box) {
          return "";
        }
        const [t, v] = box;
        return [
          formatDate(t),
          labels.max + ": " + formatValue(v[4]),
          labels.q3 + ": " + formatValue(v[3]),
          labels.median + ": " + formatValue(v[2]),
          labels.q1 + ": " + formatValue(v[1]),
          labels.min + ": " + formatValue(v[0]),
        ].join("\n");
      },
    },
    xAxis: {
      type: "category",
      data: items.map(([t]) => formatDate(t)),
      // The first and last dates stay inside the tile.
      axisLabel: {
        color: theme.muted,
        hideOverlap: true,
        alignMinLabel: "left",
        alignMaxLabel: "right",
      },
      axisLine: { lineStyle: { color: theme.grid } },
      axisTick: { show: false },
    },
    yAxis: valueAxis(theme, data.axes?.left, {}),
    series: [series],
  };
}
