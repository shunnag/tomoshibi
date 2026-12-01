// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { heatPalette } from "../charts/palette";
import { heatColors, heatFieldOf, located } from "./heat";

const row = (ts: number, values: Record<string, number>, location?: [number, number]) =>
  location ? { ts, seq: ts, values, location } : { ts, seq: ts, values };

describe("map heat colouring", () => {
  const rows = [
    row(1, { d2: 10 }, [0.01, 0.02]),
    row(2, { d2: 20, d3: 1 }, [0.02, 0.03]),
    row(3, { d2: 30 }),
    row(4, { d2: 15 }, [0.03, 0.04]),
    { ...row(5, { d2: 99 }, [0.04, 0.05]), hidden: true },
  ];

  it("keeps the visible rows that have a location", () => {
    expect(located(rows).map((r) => r.ts)).toEqual([1, 2, 4]);
  });

  it("uses the selected field when the points carry it, else the lowest present", () => {
    const pts = located(rows);
    expect(heatFieldOf(pts, "d3")).toBe("d3");
    expect(heatFieldOf(pts, "d5")).toBe("d2");
    expect(heatFieldOf(pts, undefined)).toBe("d2");
    expect(heatFieldOf([], "d1")).toBeUndefined();
  });

  it("colours from cold to hot over the shown points", () => {
    const pts = located(rows);
    expect(heatColors(pts, "d2")).toEqual([heatPalette[0], heatPalette[9], heatPalette[5]]);
    expect(heatColors(pts, undefined)).toEqual([heatPalette[5], heatPalette[5], heatPalette[5]]);
  });
});
