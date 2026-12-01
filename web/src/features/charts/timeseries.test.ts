// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { buildTimeSeriesOption, commentTargets } from "./timeseries";
import type { ChartData, ChartTheme, SeriesInput } from "./types";

const theme: ChartTheme = {
  mode: "light",
  text: "#111",
  muted: "#555",
  grid: "#ddd",
  surface: "#fff",
};

const s = (key: string, axis: 0 | 1, points: [number, number][]): SeriesInput => ({
  key,
  name: key,
  color: "#000",
  axis,
  points,
});

interface SeriesOut {
  type: string;
  data: (number | null)[][];
  stack?: string;
  yAxisIndex: number;
  markPoint?: { data: { coord: number[]; name: string }[] };
}

const seriesOf = (o: ReturnType<typeof buildTimeSeriesOption>) => o.series as SeriesOut[];

describe("buildTimeSeriesOption", () => {
  it("draws columns as bars and stacks the stacked variant by time", () => {
    const data: ChartData = {
      series: [
        s("d1", 0, [
          [1, 1],
          [2, 2],
        ]),
        s("d2", 0, [[2, 5]]),
      ],
    };
    expect(
      seriesOf(buildTimeSeriesOption(data, theme, "column")).map((x) => [x.type, x.stack]),
    ).toEqual([
      ["bar", undefined],
      ["bar", undefined],
    ]);
    const stacked = seriesOf(buildTimeSeriesOption(data, theme, "stackedcolumn"));
    expect(stacked.map((x) => x.stack)).toEqual(["total", "total"]);
    // d2 gets a 0 at time 1 so that the bars of one row stay together.
    expect(stacked[1]?.data).toEqual([
      [1, 0],
      [2, 5],
    ]);
  });

  it("keeps zero in the column axis and applies stored bounds and log scales", () => {
    const data: ChartData = {
      series: [
        s("d1", 0, [[1, 5]]),
        s("d2", 1, [
          [1, -2],
          [2, 100],
        ]),
      ],
      axes: { left: { min: 0, max: 10 }, right: { log: true } },
    };
    const o = buildTimeSeriesOption(data, theme, "line");
    const axes = o.yAxis as { type: string; min?: number; max?: number; scale: boolean }[];
    expect(axes.map((a) => [a.type, a.min, a.max, a.scale])).toEqual([
      ["value", 0, 10, false],
      ["log", undefined, undefined, false],
    ]);
    // A log axis cannot show -2.
    expect(seriesOf(o)[1]?.data).toEqual([
      [1, null],
      [2, 100],
    ]);
    const col = buildTimeSeriesOption({ series: [s("d1", 0, [[1, 5]])] }, theme, "column");
    expect((col.yAxis as { scale: boolean }[])[0]?.scale).toBe(false);
    const line = buildTimeSeriesOption({ series: [s("d1", 0, [[1, 5]])] }, theme, "line");
    expect((line.yAxis as { scale: boolean }[])[0]?.scale).toBe(true);
  });

  it("names each axis after its fields when several are shown", () => {
    const o = buildTimeSeriesOption(
      {
        series: [
          s("d1", 0, []),
          { ...s("d2", 1, []), name: "humidity" },
          { ...s("d3", 0, []), name: "c" },
        ],
      },
      theme,
      "line",
    );
    expect((o.yAxis as { name?: string }[]).map((a) => a.name)).toEqual(["d1, c", "humidity"]);
  });

  it("marks comments on the lowest-numbered series that has a value, not on aggregated data", () => {
    const data: ChartData = {
      series: [
        s("d1", 0, [[1, 10]]),
        s("d2", 1, [
          [1, 20],
          [2, 30],
        ]),
      ],
      comments: [
        [1, "door open"],
        [2, "cleaned"],
        [3, "no value"],
      ],
    };
    const out = seriesOf(buildTimeSeriesOption(data, theme, "line"));
    expect(out[0]?.markPoint?.data).toEqual([
      { name: "door open", coord: [1, 10], value: "door open" },
    ]);
    expect(out[1]?.markPoint?.data).toEqual([
      { name: "cleaned", coord: [2, 30], value: "cleaned" },
    ]);
    const agg = seriesOf(buildTimeSeriesOption({ ...data, bucketMin: 10 }, theme, "line"));
    expect(agg.every((x) => x.markPoint === undefined)).toBe(true);
    expect([...commentTargets(data.series, data.comments ?? []).keys()]).toEqual([0, 1]);
  });

  it("puts the local time, the values and the comment in the tooltip", () => {
    const ts = new Date(2026, 10, 30, 8, 0, 0).getTime();
    const o = buildTimeSeriesOption(
      { series: [s("d1", 0, [[ts, 12.5]])], comments: [[ts, "window open"]] },
      theme,
      "line",
    );
    const formatter = (o.tooltip as { formatter: (p: unknown) => string }).formatter;
    const text = formatter([{ axisValue: ts, value: [ts, 12.5], seriesName: "temp", marker: "" }]);
    expect(text.split("\n")).toEqual(["2026/11/30 08:00:00", "temp: 12.5", "✎ window open"]);
  });
});
