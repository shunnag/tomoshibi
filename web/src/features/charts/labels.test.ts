// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { dictionaries } from "../../i18n";
import { chartLabel } from "./labels";
import { chartTypeSpecs } from "./options";

describe("chart labels", () => {
  const keys = chartTypeSpecs.flatMap((spec) => [
    spec.labelKey,
    ...spec.options.flatMap((o) => [
      o.labelKey,
      ...(o.kind === "select" ? o.choices.map((c) => c.labelKey) : []),
    ]),
  ]);

  it("resolve every label key of the option contract in every locale", () => {
    expect(keys.length).toBeGreaterThan(30);
    for (const [locale, t] of Object.entries(dictionaries)) {
      for (const k of keys) {
        const label = chartLabel(t, k);
        expect(label, locale + " " + k).not.toBe(k);
        expect(label.trim(), locale + " " + k).not.toBe("");
      }
    }
  });

  it("keeps the namespace apart from keys that contain dots", () => {
    const t = dictionaries.ja;
    expect(chartLabel(t, "chartOpt.calc")).toBe(t.chartOpt.calc);
    expect(chartLabel(t, "chartOpt.calc.none")).toBe(t.chartOpt["calc.none"]);
    expect(chartLabel(t, "chartType.boxplot")).toBe(t.chartType.boxplot);
    expect(chartLabel(t, "chartOpt.nope")).toBe("chartOpt.nope");
    expect(chartLabel(t, "app.name")).toBe("app.name");
    expect(chartLabel(t, "plain")).toBe("plain");
  });
});
