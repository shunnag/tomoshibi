// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// The timeline and state charts: one row per field on a time axis, drawn
// with an ECharts custom series (DESIGN 12.2).
import type { CustomSeriesRenderItem } from "echarts";
import type { ChartOption } from "./echarts";
import { formatDateTime, timeLabel, timeSpan } from "./format";
import { stateColor } from "./palette";
import { onSpans, stateSpans } from "./spans";
import type { ChartData, ChartTheme } from "./types";

/** renderSpan draws one span [row, start, end] as a bar of its row. */
const renderSpan: CustomSeriesRenderItem = (params, api) => {
  const row = Number(api.value(0));
  const start = api.coord([Number(api.value(1)), row]);
  const end = api.coord([Number(api.value(2)), row]);
  const size = api.size?.([0, 1]);
  const h = (Array.isArray(size) ? (size[1] ?? 0) : 0) * 0.6;
  const sys = params.coordSys as unknown as { x: number; width: number };
  const x0 = start[0] ?? 0;
  const left = Math.max(x0, sys.x);
  const right = Math.min(Math.max(end[0] ?? 0, x0 + 2), sys.x + sys.width);
  if (right <= left) {
    return null;
  }
  return {
    type: "rect",
    shape: { x: left, y: (start[1] ?? 0) - h / 2, width: right - left, height: h },
    style: { fill: api.visual("color") as string },
  };
};

type Kind = "timeline" | "state";

/**
 * buildRowsOption draws the timeline (operating state) and state charts
 * (SPEC 4.7): one row per selected field, the first field on top. Timeline
 * bars are the "on" spans of a field (value >= its threshold, default
 * 0.5) in the field colour; state bars are the spans of constant state
 * in the state palette, state 0 drawing nothing.
 */
export function buildRowsOption(data: ChartData, theme: ChartTheme, kind: Kind): ChartOption {
  const names = data.series.map((s) => s.name);
  const items = data.series.flatMap((s, row) =>
    kind === "timeline"
      ? onSpans(s.points, s.threshold ?? 0.5).map(([a, b]) => ({
          name: s.name,
          value: [row, a, b],
          itemStyle: { color: s.color },
        }))
      : stateSpans(s.points).map(([a, b, state]) => ({
          name: s.name,
          value: [row, a, b, state],
          itemStyle: { color: stateColor(state) ?? theme.grid },
        })),
  );
  let lo = Infinity;
  let hi = -Infinity;
  for (const s of data.series) {
    const first = s.points[0];
    const last = s.points[s.points.length - 1];
    if (first && last) {
      lo = Math.min(lo, first[0]);
      hi = Math.max(hi, last[0]);
    }
  }
  const label = timeLabel(timeSpan(data.series));
  return {
    animation: false,
    textStyle: { color: theme.text },
    grid: { left: 8, right: 16, top: 12, bottom: 28 },
    tooltip: {
      trigger: "item",
      renderMode: "richText",
      backgroundColor: theme.surface,
      borderColor: theme.grid,
      textStyle: { color: theme.text },
      formatter: (params: unknown) => {
        const p = params as { name?: string; value?: unknown };
        if (!Array.isArray(p.value)) {
          return "";
        }
        const v = p.value as number[];
        const head = (p.name ?? "") + (kind === "state" ? " = " + String(v[3] ?? "") : "");
        return head + "\n" + formatDateTime(v[1] ?? 0) + " – " + formatDateTime(v[2] ?? 0);
      },
    },
    xAxis: {
      type: "time",
      ...(Number.isFinite(lo) && hi > lo ? { min: lo, max: hi } : {}),
      axisLabel: { color: theme.muted, hideOverlap: true, formatter: label },
      axisLine: { lineStyle: { color: theme.grid } },
      splitLine: { show: true, lineStyle: { color: theme.grid } },
    },
    yAxis: {
      type: "category",
      data: names,
      inverse: true,
      axisLabel: { color: theme.text, width: 96, overflow: "truncate" },
      axisLine: { lineStyle: { color: theme.grid } },
      axisTick: { show: false },
      splitLine: { show: true, lineStyle: { color: theme.grid } },
    },
    series: [
      {
        type: "custom",
        renderItem: renderSpan,
        encode: { x: [1, 2], y: 0 },
        data: items,
      },
    ],
  };
}
