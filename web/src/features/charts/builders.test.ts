// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { buildBarOption } from "./bar";
import { boxes, buildBoxplotOption } from "./boxplot";
import { buildGaugeOption, gaugeBands, zoneColors } from "./gauge";
import { stateColor } from "./palette";
import { buildRowsOption } from "./rows";
import { buildScatterOption, scatterPoints } from "./scatter";
import type { ChartData, ChartTheme, SeriesInput } from "./types";

const theme: ChartTheme = {
  mode: "light",
  text: "#111",
  muted: "#555",
  grid: "#ddd",
  surface: "#fff",
};
const s = (
  key: string,
  axis: 0 | 1,
  points: [number, number][],
  color = "#123456",
): SeriesInput => ({
  key,
  name: key,
  color,
  axis,
  points,
});

describe("scatter", () => {
  const data: ChartData = {
    series: [
      s("d3", 0, [
        [1, 10],
        [2, 20],
        [3, 30],
      ]),
      s("d5", 1, [
        [1, 1],
        [3, 3],
      ]),
    ],
    axes: { left: { min: 0 }, right: { max: 5, log: true } },
  };

  it("pairs the x and y fields of the same rows", () => {
    expect(scatterPoints(data)).toEqual([
      [10, 1, 1],
      [30, 3, 3],
    ]);
  });

  it("bounds x with v0 and y with v1 and has no legend", () => {
    const o = buildScatterOption(data, theme);
    expect(o.xAxis).toMatchObject({ type: "value", min: 0, name: "d3" });
    expect(o.yAxis).toMatchObject({ type: "log", max: 5, name: "d5" });
    expect(o.legend).toBeUndefined();
    const formatter = (o.tooltip as { formatter: (p: unknown) => string }).formatter;
    expect(formatter({ value: [10, 1, new Date(2026, 10, 30, 1, 2, 3).getTime()] })).toBe(
      "2026/11/30 01:02:03\nd3: 10\nd5: 1",
    );
  });

  it("lists every value of the row in the tooltip when the rows are known", () => {
    const ts = new Date(2026, 10, 30, 1, 2, 3).getTime();
    const o = buildScatterOption(
      {
        ...data,
        rows: [{ ts, seq: 1, values: { d1: 7, d3: 10, d5: 1 } }],
        fields: Array.from({ length: 8 }, (_, i) => ({ name: "f" + String(i + 1), color: "#000" })),
      },
      theme,
    );
    const formatter = (o.tooltip as { formatter: (p: unknown) => string }).formatter;
    expect(formatter({ value: [10, 1, ts] })).toBe("2026/11/30 01:02:03\nf1: 7\nf3: 10\nf5: 1");
  });
});

describe("timeline and state rows", () => {
  it("draws on spans in the field colour, one row per field", () => {
    const o = buildRowsOption(
      {
        series: [
          {
            ...s(
              "d1",
              0,
              [
                [1, 0],
                [2, 2],
                [3, 1],
              ],
              "#aa0000",
            ),
            threshold: 1.5,
          },
          s(
            "d2",
            0,
            [
              [1, 1],
              [3, 1],
            ],
            "#00aa00",
          ),
        ],
      },
      theme,
      "timeline",
    );
    expect(o.yAxis).toMatchObject({ type: "category", data: ["d1", "d2"], inverse: true });
    const items = (o.series as { data: { value: number[]; itemStyle: { color: string } }[] }[])[0]
      ?.data;
    expect(items?.map((d) => [d.value, d.itemStyle.color])).toEqual([
      [[0, 2, 3], "#aa0000"],
      [[1, 1, 3], "#00aa00"],
    ]);
  });

  it("colours states from the state palette and skips state 0", () => {
    const o = buildRowsOption(
      {
        series: [
          s("d1", 0, [
            [1, 3],
            [2, 0],
            [3, 70],
            [4, 70],
          ]),
        ],
      },
      theme,
      "state",
    );
    const items = (o.series as { data: { value: number[]; itemStyle: { color: string } }[] }[])[0]
      ?.data;
    expect(items?.map((d) => [d.value, d.itemStyle.color])).toEqual([
      [[0, 1, 2, 3], stateColor(3)],
      [[0, 3, 4, 70], stateColor(6)],
    ]);
  });
});

describe("gauge", () => {
  it("turns the zones into colour stops, red over yellow over green", () => {
    expect(
      gaugeBands(
        [
          { color: "green", from: 0, to: 60 },
          { color: "yellow", from: 50, to: 80 },
          { color: "red", from: 90, to: 120 },
          { color: "green", from: 10, to: 5 },
        ],
        "#ccc",
      ),
    ).toEqual([
      [0.5, zoneColors.green],
      [0.8, zoneColors.yellow],
      [0.9, "#ccc"],
      [1, zoneColors.red],
    ]);
    expect(gaugeBands([], "#ccc")).toEqual([[1, "#ccc"]]);
  });

  it("shows the latest value with the needle pegged at the ends; 0..100 by default", () => {
    const g = (points: [number, number][], opts = {}) =>
      (
        buildGaugeOption(s("d1", 0, points), theme, opts).series as {
          min: number;
          max: number;
          data: { value: number }[];
          detail: { formatter: () => string };
        }[]
      )[0];
    const over = g([
      [1, 5],
      [2, 140],
    ]);
    expect([over?.min, over?.max, over?.data[0]?.value, over?.detail.formatter()]).toEqual([
      0,
      100,
      100,
      "140",
    ]);
    const none = g([], { min: -10, max: 10 });
    expect([none?.min, none?.data[0]?.value, none?.detail.formatter()]).toEqual([-10, 0, "0"]);
    const bad = g([[1, 5]], { min: 10, max: 10 });
    expect([bad?.min, bad?.max]).toEqual([0, 100]);
  });
});

describe("bar of current values", () => {
  it("draws one bar per field with its latest value in the field colour", () => {
    const o = buildBarOption(
      {
        series: [
          s(
            "d1",
            0,
            [
              [1, 1],
              [2, 7],
            ],
            "#aa0000",
          ),
          s("d2", 0, [], "#00aa00"),
        ],
        axes: { left: { max: 10 } },
      },
      theme,
    );
    expect(o.xAxis).toMatchObject({ type: "category", data: ["d1", "d2"] });
    expect(o.yAxis).toMatchObject({ max: 10 });
    const bars = (
      o.series as { data: { value: number | null; itemStyle: { color: string } }[] }[]
    )[0]?.data;
    expect(bars?.map((b) => [b.value, b.itemStyle.color])).toEqual([
      [7, "#aa0000"],
      [null, "#00aa00"],
    ]);
  });
});

describe("box plot", () => {
  const box = (t: number, v: number[]) => v.map((x, i) => s("d" + String(i + 1), 0, [[t, x]]));
  it("makes one box per row that has all five values", () => {
    const series = [...box(2, [1, 2, 3, 4, 5])];
    series[0] = {
      ...series[0],
      points: [
        [1, 0],
        [2, 1],
      ],
    } as SeriesInput;
    expect(boxes({ series })).toEqual([[2, [1, 2, 3, 4, 5]]]);
  });

  it("labels the x axis by date and marks comments above the box", () => {
    const t = new Date(2026, 10, 30, 23, 59, 59).getTime();
    const o = buildBoxplotOption(
      { series: box(t, [1, 2, 3, 4, 5]), comments: [[t, "rain"]] },
      theme,
    );
    expect(o.xAxis).toMatchObject({ type: "category", data: ["2026/11/30"] });
    const out = (
      o.series as { type: string; data: number[][]; markPoint?: { data: unknown[] } }[]
    )[0];
    expect(out?.type).toBe("boxplot");
    expect(out?.data).toEqual([[1, 2, 3, 4, 5]]);
    expect(out?.markPoint?.data).toEqual([{ name: "rain", coord: [0, 5], value: "rain" }]);
  });
});
