// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { ja } from "../../i18n/ja";
import { chartN, chartTitle, shownFields, tileOrder, tilePlacement, type Chart } from "./layout";

function chart(over: Partial<Chart> = {}): Chart {
  return {
    id: 1000001,
    board: 1000000,
    channel: 1000000,
    infotype: "data",
    type: "line",
    name: "",
    left: 0,
    top: 0,
    width: 4,
    options: { d1: "0", d2: "none", n: 300 },
    fields: Array.from({ length: 8 }, () => ({ name: "", color: "1" as const })),
    ...over,
  };
}

describe("chart options", () => {
  it("reads shown fields with their axis", () => {
    expect(shownFields(chart({ options: { d1: "0", d3: "1", d4: "none", d5: 1 } }))).toEqual([
      { n: 1, axis: 0 },
      { n: 3, axis: 1 },
      { n: 5, axis: 1 },
    ]);
  });

  it("accepts n as number or numeric string", () => {
    expect(chartN(chart({ options: { n: "120" } }))).toBe(120);
    expect(chartN(chart({ options: { n: "" } }))).toBe(300);
    expect(chartN(chart({ options: {} }))).toBe(300);
  });
});

describe("chartTitle", () => {
  it("prefers the chart name, then the single field's name, then chart <id>", () => {
    expect(chartTitle(chart({ name: "Room" }), ja)).toBe("Room");
    const named = chart();
    named.fields = named.fields?.map((f, i) => (i === 0 ? { ...f, name: "温度" } : f));
    expect(chartTitle(named, ja)).toBe("温度");
    expect(chartTitle(chart(), ja)).toBe("d1");
    expect(chartTitle(chart({ options: { d1: "0", d2: "0" } }), ja)).toBe("グラフ 1000001");
  });

  it("cuts to 20 characters", () => {
    expect(chartTitle(chart({ name: "abcdefghijklmnopqrstuvwxyz" }), ja)).toBe(
      "abcdefghijklmnopqrst…",
    );
  });
});

describe("layout", () => {
  it("orders tiles by top, then left", () => {
    const a = chart({ id: 1, top: 3, left: 0 });
    const b = chart({ id: 2, top: 0, left: 8 });
    const c = chart({ id: 3, top: 0, left: 4 });
    expect(tileOrder([a, b, c]).map((x) => x.id)).toEqual([3, 2, 1]);
  });

  it("places tiles on the 12-column grid with the board height", () => {
    expect(tilePlacement(chart({ left: 4, top: 3, width: 4 }), 3)).toEqual({
      column: 5,
      span: 4,
      row: 4,
      rows: 3,
      z: 10,
      opacity: 1,
    });
    expect(
      tilePlacement(chart({ left: 11, width: 6, options: { zindex: "2", opacity: "0.5" } }), 1),
    ).toMatchObject({
      column: 11,
      span: 2,
      rows: 2,
      z: 12,
      opacity: 0.5,
    });
  });
});
