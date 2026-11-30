// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import {
  aggregation,
  axisRanges,
  chartKindOf,
  gaugeZones,
  seriesParams,
  shownFields,
  toChartData,
  type ChartSource,
  type Series,
} from "./data";
import { fieldColor } from "./palette";

const fieldName = (n: number) => "f" + String(n);
const opts = { theme: "light" as const, fieldName };

const point = (ts: number, seq: number, values: Record<string, number>, extra = {}) => ({
  ts,
  seq,
  created: new Date(ts).toISOString(),
  values,
  ...extra,
});

describe("chart options", () => {
  it("picks the drawing kind by infotype for location and photo tiles", () => {
    expect(chartKindOf({ type: "line", infotype: "loc" })).toBe("loc");
    expect(chartKindOf({ type: "", infotype: "photo" })).toBe("photo");
    expect(chartKindOf({ type: "gauge", infotype: "data" })).toBe("gauge");
  });

  it("reads the shown fields per field mode", () => {
    const o = { d1: "0", d2: "1", d3: "none", d4: 1, d5: "" };
    expect(shownFields({ type: "line", options: o })).toEqual([
      { n: 1, axis: 0 },
      { n: 2, axis: 1 },
      { n: 4, axis: 1 },
    ]);
    expect(shownFields({ type: "gauge", options: o }).map((f) => f.axis)).toEqual([0, 0, 0]);
    expect(shownFields({ type: "boxplot", options: {} }).map((f) => f.n)).toEqual([1, 2, 3, 4, 5]);
    expect(shownFields({ type: "photo", infotype: "photo", options: o })).toEqual([]);
  });

  it("reads axis bounds, log scales and zones stored as numbers or strings", () => {
    expect(axisRanges({ v0Min: "0", v0Max: 10, v1log: "true", v1Min: "" })).toEqual({
      left: { min: 0, max: 10 },
      right: { log: true },
    });
    // max must exceed min when both are given.
    expect(axisRanges({ v0Min: 5, v0Max: 5 })).toEqual({ left: {}, right: {} });
    expect(gaugeZones({ GMin: 0, GMax: "60", YMin: 60, YMax: null, RMin: 90, RMax: 80 })).toEqual([
      { color: "green", from: 0, to: 60 },
    ]);
  });

  it("aggregates only time series and scatter charts with both settings", () => {
    const c = (type: string, calc: unknown, calcrange: unknown): ChartSource => ({
      type,
      options: { calc, calcrange },
    });
    expect(aggregation(c("line", "average", "15"))).toEqual({ bucketMin: 15, agg: "average" });
    expect(aggregation(c("scatter", "sum", 60))).toEqual({ bucketMin: 60, agg: "sum" });
    expect(aggregation(c("line", "none", "15"))).toBeUndefined();
    expect(aggregation(c("line", "sum", "none"))).toBeUndefined();
    expect(aggregation(c("line", "sum", "7"))).toBeUndefined();
    expect(aggregation(c("gauge", "sum", "10"))).toBeUndefined();
  });

  it("asks the data read for the zone, the aggregation and the map's fields", () => {
    expect(
      seriesParams({ type: "column", options: { calc: "sum", calcrange: "30" } }, "Asia/Tokyo"),
    ).toEqual({
      tz: "Asia/Tokyo",
      bucket_min: 30,
      agg: "sum",
    });
    expect(seriesParams({ type: "map", options: { d3: "0" } }, "UTC")).toEqual({
      tz: "UTC",
      fields: "1,2,3,4,5,6,7,8",
    });
    expect(seriesParams({ type: "scatter", options: { d1: "0", d2: "1" } }, "UTC").fields).toBe(
      "1,2,3,4,5,6,7,8",
    );
    // Aggregated scatter charts read only their own fields.
    expect(
      seriesParams({ type: "scatter", options: { calc: "sum", calcrange: "10" } }, "UTC").fields,
    ).toBeUndefined();
  });
});

describe("toChartData", () => {
  const rows: Series["rows"] = [
    point(3, 30, { d1: 3, d2: 30 }, { comment: "late" }),
    point(2, 20, { d1: 2 }, { hidden: true, comment: "hidden" }),
    point(1, 10, { d1: 1, d2: 10 }, { location: [0.03, 0.02] }),
  ];

  it("makes one series per shown field, oldest first, without hidden rows", () => {
    const d = toChartData(
      {
        type: "line",
        options: { d1: "0", d2: "1", v1Max: 50 },
        fields: [{ name: "a", color: "4" }],
      },
      { rows, lastSeq: 30 },
      opts,
    );
    expect(d.series.map((s) => [s.key, s.name, s.color, s.axis, s.points])).toEqual([
      [
        "d1",
        "f1",
        fieldColor("4", 1, "light"),
        0,
        [
          [1, 1],
          [3, 3],
        ],
      ],
      [
        "d2",
        "f2",
        fieldColor(undefined, 2, "light"),
        1,
        [
          [1, 10],
          [3, 30],
        ],
      ],
    ]);
    expect(d.comments).toEqual([[3, "late"]]);
    expect(d.axes?.right).toEqual({ max: 50 });
    expect(d.bucketMin).toBeUndefined();
  });

  it("draws aggregation buckets without comments", () => {
    const d = toChartData(
      { type: "column", options: { d1: "0", calc: "average", calcrange: "10" } },
      {
        rows: [],
        buckets: [
          { ts: 600, start: "x", values: { d1: 2 } },
          { ts: 1200, start: "y", values: { d1: null } },
        ],
        lastSeq: 9,
      },
      opts,
    );
    expect(d.series[0]?.points).toEqual([[600, 2]]);
    expect(d.bucketMin).toBe(10);
    expect(d.comments).toBeUndefined();
  });

  it("adds what each kind needs besides series", () => {
    const tl = toChartData(
      { type: "timeline", options: { d1: "0", d2: "0" } },
      { rows, lastSeq: 1, thresholds: { d2: 15 } },
      opts,
    );
    expect(tl.series.map((s) => s.threshold)).toEqual([0.5, 15]);
    const g = toChartData(
      { type: "gauge", options: { d1: "0", GMin: 0, GMax: 50 } },
      { rows, lastSeq: 1 },
      opts,
    );
    expect(g.zones).toEqual([{ color: "green", from: 0, to: 50 }]);
    const list = toChartData({ type: "list", options: {} }, { rows, lastSeq: 1 }, opts);
    expect(list.rows?.map((r) => [r.ts, r.hidden === true])).toEqual([
      [1, false],
      [2, true],
      [3, false],
    ]);
    expect(list.fields).toHaveLength(8);
    const map = toChartData({ type: "map", options: { d2: "0" } }, { rows, lastSeq: 1 }, opts);
    expect(map.rows?.map((r) => r.ts)).toEqual([1, 3]);
    expect(map.heatField).toBe("d2");
    const loc = toChartData(
      { type: "loc", infotype: "loc", options: {} },
      { rows: [], lastSeq: 0, location: [1, 2] },
      opts,
    );
    expect(loc.location).toEqual([1, 2]);
    expect(
      toChartData({ type: "loc", infotype: "loc", options: {} }, { rows: [], lastSeq: 0 }, opts)
        .location,
    ).toBeNull();
    const ph = toChartData(
      { type: "photo", infotype: "photo", options: {} },
      { rows: [], lastSeq: 0, photo: "https://example.invalid/p.png" },
      opts,
    );
    expect(ph.photo).toBe("https://example.invalid/p.png");
  });

  it("passes the row editor to list charts only", () => {
    const edit = { save: () => Promise.resolve() };
    expect(toChartData({ type: "list", options: {} }, undefined, { ...opts, edit }).edit).toBe(
      edit,
    );
    expect(
      toChartData({ type: "line", options: {} }, undefined, { ...opts, edit }).edit,
    ).toBeUndefined();
  });
});
