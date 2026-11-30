// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { ChartOption } from "./echarts";
import { formatDateTime, formatValue, timeLabel, timeSpan } from "./format";
import type { AxisRange, ChartData, ChartTheme, SeriesInput } from "./types";

export type TimeSeriesKind = "line" | "smooth" | "column" | "stackedcolumn";

/** Symbols are hidden above this many points (README.md). */
export const symbolLimit = 60;

/** One entry of the axis tooltip's params (the members used here). */
export interface AxisTooltipParam {
  value?: unknown;
  seriesName?: string;
  marker?: string;
  axisValue?: unknown;
}

/** valueAxis returns a value axis with the stored bounds (SPEC 4.7). */
export function valueAxis(
  theme: ChartTheme,
  range: AxisRange | undefined,
  opts: {
    position?: "left" | "right" | "bottom";
    name?: string;
    zeroBased?: boolean;
    grid?: boolean;
  },
) {
  const log = range?.log === true;
  const fixed = range?.min !== undefined || range?.max !== undefined;
  return {
    type: log ? ("log" as const) : ("value" as const),
    ...(opts.position ? { position: opts.position } : {}),
    ...(range?.min !== undefined ? { min: range.min } : {}),
    ...(range?.max !== undefined ? { max: range.max } : {}),
    // A "nice" automatic range; columns keep zero in it.
    scale: !fixed && !log && opts.zeroBased !== true,
    ...(opts.name
      ? {
          name: opts.name,
          nameLocation: "end" as const,
          nameGap: 8,
          nameTextStyle: { color: theme.muted, fontSize: 11 },
        }
      : {}),
    axisLabel: { color: theme.muted, hideOverlap: true },
    axisLine: { show: false },
    splitLine: { show: opts.grid ?? true, lineStyle: { color: theme.grid } },
  };
}

/** plotValue drops values a log axis cannot show. */
function plotValue(v: number, log: boolean): number | null {
  return log && !(v > 0) ? null : v;
}

/**
 * commentTargets places each comment on the lowest-numbered series that
 * has a value at its time (SPEC 4.7): series index -> [time, value, text].
 */
export function commentTargets(
  series: readonly SeriesInput[],
  comments: readonly (readonly [number, string])[],
): Map<number, [number, number, string][]> {
  const out = new Map<number, [number, number, string][]>();
  if (comments.length === 0) {
    return out;
  }
  const byTime = series.map((s) => new Map(s.points.map(([t, v]) => [t, v])));
  for (const [ts, text] of comments) {
    const i = byTime.findIndex((m) => m.has(ts));
    const v = i >= 0 ? byTime[i]?.get(ts) : undefined;
    if (v === undefined) {
      continue;
    }
    const list = out.get(i) ?? [];
    list.push([ts, v, text]);
    out.set(i, list);
  }
  return out;
}

/**
 * buildTimeSeriesOption draws line, smooth line, column and stacked column
 * charts on a time axis (SPEC 4.7, DESIGN 12.2): one series per field in
 * its field colour, a right axis only when a series uses it, stored axis
 * bounds and log scales, axis titles of the fields on each axis, the
 * legend below for several fields, comment
 * markers on the lowest-numbered series (not on aggregated data), times
 * in the viewer's zone with the date once the span exceeds a day.
 */
export function buildTimeSeriesOption(
  data: ChartData,
  theme: ChartTheme,
  kind: TimeSeriesKind,
): ChartOption {
  const right = data.series.some((s) => s.axis === 1);
  const bars = kind === "column" || kind === "stackedcolumn";
  const many = data.series.reduce((n, s) => Math.max(n, s.points.length), 0) > symbolLimit;
  // One series needs no legend: the tile title names the field.
  const legend = data.series.length > 1;
  const names = (axis: 0 | 1) =>
    data.series
      .filter((s) => s.axis === axis)
      .map((s) => s.name)
      .join(", ");
  const leftRange = data.axes?.left;
  const rightRange = data.axes?.right;
  const logOf = (axis: 0 | 1) => (axis === 1 ? rightRange?.log : leftRange?.log) === true;

  // Stacked columns stack by time: every series gets every time (0 where
  // the field is missing), so that bars of one row stay together.
  let points = data.series.map((s) => s.points);
  if (kind === "stackedcolumn") {
    const times = [...new Set(data.series.flatMap((s) => s.points.map(([t]) => t)))].sort(
      (a, b) => a - b,
    );
    points = data.series.map((s) => {
      const m = new Map(s.points.map(([t, v]) => [t, v]));
      return times.map((t) => [t, m.get(t) ?? 0] as const);
    });
  }
  const comments = data.bucketMin ? [] : (data.comments ?? []);
  const marks = commentTargets(data.series, comments);
  const commentAt = new Map(comments.map(([t, text]) => [t, text]));
  const span = timeSpan(data.series);
  const label = timeLabel(span);

  return {
    animation: false,
    color: data.series.map((s) => s.color),
    textStyle: { color: theme.text },
    // The bottom margin holds the time labels, and the legend below them.
    // Axis titles name the fields of each axis (SPEC 4.7).
    grid: { left: 8, right: right ? 8 : 16, top: 26, bottom: legend ? 56 : 28 },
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
      formatter: (params: unknown) => {
        const list = (Array.isArray(params) ? params : [params]) as AxisTooltipParam[];
        const first = list[0];
        const ts = Number(first?.axisValue ?? (Array.isArray(first?.value) ? first.value[0] : NaN));
        const lines = Number.isFinite(ts) ? [formatDateTime(ts)] : [];
        for (const p of list) {
          const v: unknown = Array.isArray(p.value) ? p.value[1] : null;
          if (typeof v === "number") {
            lines.push((p.marker ?? "") + (p.seriesName ?? "") + ": " + formatValue(v));
          }
        }
        const text = commentAt.get(ts);
        if (text) {
          lines.push("✎ " + text);
        }
        return lines.join("\n");
      },
    },
    xAxis: {
      type: "time",
      axisLabel: { color: theme.muted, hideOverlap: true, formatter: label },
      axisLine: { lineStyle: { color: theme.grid } },
      splitLine: { show: false },
    },
    yAxis: right
      ? [
          valueAxis(theme, leftRange, {
            position: "left",
            zeroBased: bars,
            name: names(0),
          }),
          valueAxis(theme, rightRange, {
            position: "right",
            zeroBased: bars,
            grid: false,
            name: names(1),
          }),
        ]
      : [valueAxis(theme, leftRange, { position: "left", zeroBased: bars, name: names(0) })],
    series: data.series.map((s, i) => {
      const log = logOf(s.axis);
      const pts = points[i] ?? [];
      const common = {
        id: s.key,
        name: s.name,
        yAxisIndex: right ? s.axis : 0,
        data: pts.map(([t, v]) => [t, plotValue(v, log)]),
        color: s.color,
        emphasis: { focus: "series" as const },
        ...(marks.has(i)
          ? {
              markPoint: {
                symbol: "pin",
                symbolSize: 22,
                label: { show: false },
                itemStyle: { color: s.color, borderColor: theme.surface, borderWidth: 1 },
                data: (marks.get(i) ?? []).map(([t, v, text]) => ({
                  name: text,
                  coord: [t, plotValue(v, log) ?? 0],
                  value: text,
                })),
              },
            }
          : {}),
      };
      if (bars) {
        return {
          ...common,
          type: "bar" as const,
          barMaxWidth: 24,
          ...(kind === "stackedcolumn" ? { stack: "total" } : {}),
        };
      }
      return {
        ...common,
        type: "line" as const,
        showSymbol: !many,
        symbolSize: 5,
        smooth: kind === "smooth",
        lineStyle: { width: 2 },
      };
    }),
  };
}
