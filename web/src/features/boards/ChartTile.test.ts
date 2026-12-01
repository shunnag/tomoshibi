// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { en } from "../../i18n/en";
import { ja } from "../../i18n/ja";
import type { ChartData } from "../charts";
import { hasData, tileSummary } from "./ChartTile";

const series = (points: [number, number][]): ChartData["series"][number] => ({
  key: "d1",
  name: "気温",
  color: "#000",
  axis: 0,
  points,
});

describe("hasData", () => {
  it("never reports location and photo tiles as empty", () => {
    expect(hasData("loc", { series: [] })).toBe(true);
    expect(hasData("photo", { series: [] })).toBe(true);
  });

  it("reads rows for the list and the map, points for the others", () => {
    expect(hasData("list", { series: [series([[1, 2]])] })).toBe(false);
    expect(hasData("list", { series: [], rows: [{ ts: 1, seq: 1, values: {} }] })).toBe(true);
    expect(hasData("line", { series: [series([])] })).toBe(false);
    // An aggregated read has buckets and no rows: its points count.
    expect(hasData("line", { series: [series([[1, 2]])], bucketMin: 10 })).toBe(true);
  });
});

describe("tileSummary", () => {
  it("names the chart type of every kind", () => {
    const data = { series: [series([[Date.UTC(2026, 0, 1), 21.5]])] };
    expect(tileSummary(ja, "column", data, "ja", 1)).toMatch(
      /^縦棒グラフ。気温。1 件のデータ。最新値 気温 21.5/,
    );
    expect(tileSummary(en, "gauge", data, "en", 1)).toMatch(/^Meter\. /);
    expect(tileSummary(ja, "photo", { series: [] }, "ja", 0)).toBe("写真");
  });
});
