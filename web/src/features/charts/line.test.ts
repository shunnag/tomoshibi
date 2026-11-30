// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { buildLineOption } from "./line";
import type { ChartTheme } from "./types";

const theme: ChartTheme = {
  mode: "light",
  text: "#111",
  muted: "#555",
  grid: "#ddd",
  surface: "#fff",
};

describe("buildLineOption", () => {
  it("draws one series per field on a time axis in the field colours", () => {
    const o = buildLineOption(
      {
        series: [
          {
            key: "d1",
            name: "温度",
            color: "#0072B2",
            axis: 0,
            points: [
              [1, 20],
              [2, 21],
            ],
          },
          { key: "d2", name: "d2", color: "#D55E00", axis: 0, points: [[1, 40]] },
        ],
      },
      theme,
    );
    expect(o.xAxis).toMatchObject({ type: "time" });
    expect(Array.isArray(o.yAxis) && o.yAxis.length).toBe(1);
    const series = o.series as {
      name: string;
      color: string;
      data: number[][];
      type: string;
      yAxisIndex: number;
    }[];
    expect(series.map((s) => [s.type, s.name, s.color, s.yAxisIndex])).toEqual([
      ["line", "温度", "#0072B2", 0],
      ["line", "d2", "#D55E00", 0],
    ]);
    expect(series[0]?.data).toEqual([
      [1, 20],
      [2, 21],
    ]);
    expect(o.tooltip).toMatchObject({ trigger: "axis", renderMode: "richText" });
    expect(o.animation).toBe(false);
    expect(o.legend).toMatchObject({ show: true, bottom: 0 });
  });

  it("leaves out the legend for a single field", () => {
    const o = buildLineOption(
      { series: [{ key: "d1", name: "a", color: "#000", axis: 0, points: [[1, 1]] }] },
      theme,
    );
    expect(o.legend).toMatchObject({ show: false });
    expect(o.grid).toMatchObject({ bottom: 28 });
  });

  it("adds a right axis only when a series uses it", () => {
    const o = buildLineOption(
      {
        series: [
          { key: "d1", name: "a", color: "#000", axis: 0, points: [] },
          { key: "d2", name: "b", color: "#111", axis: 1, points: [] },
        ],
      },
      theme,
    );
    expect(Array.isArray(o.yAxis) && o.yAxis.map((a) => a.position)).toEqual(["left", "right"]);
    expect((o.series as { yAxisIndex: number }[]).map((s) => s.yAxisIndex)).toEqual([0, 1]);
  });

  it("hides point symbols on long series and supports smooth lines", () => {
    const points: [number, number][] = Array.from({ length: 100 }, (_, i) => [i, i]);
    const o = buildLineOption(
      { series: [{ key: "d1", name: "a", color: "#000", axis: 0, points }] },
      theme,
      { smooth: true },
    );
    expect(o.series).toMatchObject([{ showSymbol: false, smooth: true }]);
  });
});
