// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { chartTypeSpecs } from "../charts/options";
import { en } from "../../i18n/en";
import { ja } from "../../i18n/ja";
import {
  chartBody,
  formOf,
  groupOf,
  newForm,
  optionGroups,
  pointCap,
  retype,
  validateForm,
  type ChartForm,
} from "./chartForm";
import { chartLabel } from "../charts/labels";
import type { Schemas } from "../../api";

function chart(over: Partial<Schemas["Chart"]> = {}): Schemas["Chart"] {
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
    options: {},
    ...over,
  };
}

describe("chart labels", () => {
  it("resolve every label key of the option contract in both languages", () => {
    const keys = chartTypeSpecs.flatMap((s) => [
      s.labelKey,
      ...s.options.flatMap((o) => [
        o.labelKey,
        ...(o.kind === "select" ? o.choices.map((c) => c.labelKey) : []),
      ]),
    ]);
    for (const dict of [ja, en]) {
      for (const k of keys) {
        expect(chartLabel(dict, k), k).not.toBe(k);
      }
    }
  });
});

describe("chart form", () => {
  it("reads stored options tolerantly", () => {
    const f = formOf(
      chart({
        type: "smooth",
        options: {
          d1: 0,
          d2: "1",
          d3: "none",
          n: "120",
          datepick: "true",
          calc: "sum",
          calcrange: 15,
          v0Min: "",
          v0Max: 40,
          opacity: "0.5",
        },
      }),
    );
    expect(f.type).toBe("smooth");
    expect(f.fields.slice(0, 3)).toEqual(["0", "1", "none"]);
    expect(f.values).toMatchObject({
      n: "120",
      datepick: true,
      calc: "sum",
      calcrange: "15",
      v0Min: "",
      v0Max: "40",
      opacity: "0.5",
    });
  });

  it("chooses the descriptor of location and photo tiles by their kind", () => {
    expect(formOf(chart({ infotype: "loc", type: "line" })).type).toBe("loc");
    expect(formOf(chart({ infotype: "photo", type: "line" })).type).toBe("photo");
  });

  it("builds the request body from the descriptors", () => {
    const f: ChartForm = { ...newForm("gauge", 7), name: "電力" };
    f.values = { ...f.values, v0Min: "0", v0Max: "3000", GMin: "0", GMax: "60" };
    expect(chartBody(f, true)).toEqual({
      name: "電力",
      channel: 7,
      type: "gauge",
      infotype: "data",
      options: {
        d1: "0",
        d2: "none",
        d3: "none",
        d4: "none",
        d5: "none",
        d6: "none",
        d7: "none",
        d8: "none",
        v0Min: 0,
        v0Max: 3000,
        GMin: 0,
        GMax: 60,
        YMin: "",
        YMax: "",
        RMin: "",
        RMax: "",
        opacity: "",
        zindex: "",
      },
    });
    const loc = chartBody(newForm("loc", 7), true);
    expect(loc.type).toBeUndefined();
    expect(loc.infotype).toBe("loc");
    expect(chartBody(newForm("line", 7), false).infotype).toBeUndefined();
  });

  it("validates like the server (SPEC 4.7)", () => {
    const line = newForm("line", 7);
    expect(validateForm(line, 3000)).toEqual([]);
    expect(validateForm({ ...line, fields: line.fields.map(() => "none") }, 3000)).toEqual([
      { key: "fields", code: "no_field" },
    ]);
    expect(validateForm({ ...line, values: { ...line.values, n: "5000" } }, 3000)).toEqual([
      { key: "n", code: "range", min: 1, max: 3000 },
    ]);
    expect(
      validateForm({ ...line, values: { ...line.values, v0Min: "5", v0Max: "5" } }, 3000),
    ).toEqual([{ key: "v0Max", code: "not_above_min" }]);
    expect(
      validateForm({ ...line, values: { ...line.values, v1log: true, v1Min: "-1" } }, 3000),
    ).toEqual([{ key: "v1log", code: "negative_bound" }]);
    const gauge = newForm("gauge", 7);
    expect(validateForm({ ...gauge, values: { ...gauge.values, GMin: "10" } }, 3000)).toEqual([
      { key: "GMax", code: "incomplete_zone" },
    ]);
    expect(validateForm(newForm("list", null), 3000)).toEqual([
      { key: "channel", code: "required" },
    ]);
    const scatter = newForm("scatter", 7);
    expect(validateForm(scatter, 3000)).toEqual([]);
    expect(
      validateForm(
        { ...scatter, fields: ["0", "0", "none", "none", "none", "none", "none", "none"] },
        3000,
      ),
    ).toEqual([{ key: "fields", code: "xy_fields" }]);
  });

  it("keeps shared options when the type changes", () => {
    const f = {
      ...newForm("line", 7),
      fields: ["0", "1", "1", "none", "none", "none", "none", "none"] as ChartForm["fields"],
    };
    f.values = { ...f.values, n: "50" };
    const map = retype(f, "map");
    expect(map.fields.filter((x) => x === "0")).toHaveLength(1);
    expect(map.values.n).toBe("50");
    const scatter = retype(f, "scatter");
    expect(scatter.fields.slice(0, 2)).toEqual(["0", "1"]);
  });
});

describe("point count cap", () => {
  it("is read.max_rows, at most 6000", () => {
    expect(pointCap({ max: 6000 }, 3000)).toBe(3000);
    expect(pointCap({ max: 6000 }, 10000)).toBe(6000);
    expect(pointCap({}, 500)).toBe(500);
    const line = newForm("line", 70001);
    line.fields = line.fields.map((v, i) => (i === 0 ? "0" : v));
    const withN = (n: string) => ({ ...line, values: { ...line.values, n } });
    expect(validateForm(withN("6000"), 10000)).toEqual([]);
    expect(validateForm(withN("6001"), 10000)).toEqual([
      { key: "n", code: "range", min: 1, max: 6000 },
    ]);
    expect(validateForm(withN("3001"), 3000)).toEqual([
      { key: "n", code: "range", min: 1, max: 3000 },
    ]);
  });
});

describe("option groups of the settings dialog", () => {
  const groups = (type: string) => {
    const spec = chartTypeSpecs.find((s) => s.type === type);
    if (!spec) {
      throw new Error(type);
    }
    return optionGroups(spec).map((g) => g.id + ":" + g.fields.map((f) => f.key).join(","));
  };

  it("orders count and date, aggregation, the axes and the appearance", () => {
    expect(groups("line")).toEqual([
      "count:n,datepick",
      "calc:calc,calcrange",
      "axis0:v0Min,v0Max,v0log",
      "axis1:v1Min,v1Max,v1log",
      "layer:opacity,zindex",
    ]);
    expect(groups("scatter")).toEqual([
      "count:n,datepick",
      "axis0:v0Min,v0Max,v0log",
      "axis1:v1Min,v1Max,v1log",
      "layer:opacity,zindex",
    ]);
    expect(groups("gauge")).toEqual([
      "axis0:v0Min,v0Max",
      "zones:GMin,GMax,YMin,YMax,RMin,RMax",
      "layer:opacity,zindex",
    ]);
    expect(groups("photo")).toEqual(["layer:opacity,zindex"]);
  });

  it("places every option of the contract in exactly one group", () => {
    for (const spec of chartTypeSpecs) {
      const keys = optionGroups(spec).flatMap((g) => g.fields.map((f) => f.key));
      expect(keys.sort(), spec.type).toEqual(
        spec.options
          .map((o) => o.key)
          .filter((k) => k !== "name")
          .sort(),
      );
      expect(
        keys.every((k) => groupOf(k) !== "other"),
        spec.type,
      ).toBe(true);
    }
  });
});
