// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { en } from "../../i18n/en";
import { ja } from "../../i18n/ja";
import { conditionText, fieldName, receptionState, ruleSummary, type DataMonitor } from "./hooks";

const rule: DataMonitor = {
  index: 0,
  field: "d1",
  num: 3,
  calc: "avg",
  eval: "in",
  val1: 1.5,
  val2: 20,
  notify: 7,
  active: true,
  notified: false,
};

describe("monitor texts", () => {
  it("word conditions with their values", () => {
    expect(conditionText(rule, ja)).toBe("1.5 より大きく 20 より小さい");
    expect(conditionText({ ...rule, eval: "le", val1: 3 }, en)).toBe("is at most 3");
  });

  it("name fields and whole rules", () => {
    const fields = [{ name: "気温" }, { name: "" }];
    expect(fieldName(fields, "d1")).toBe("気温 (d1)");
    expect(fieldName(fields, "d2")).toBe("d2");
    expect(ruleSummary(rule, fields, en)).toBe(
      "Average of the latest 3 values of 気温 (d1) is between 1.5 and 20",
    );
  });
});

describe("receptionState", () => {
  const at = Date.parse("2026-11-30T03:00:00Z");
  it("is ok within the interval and late after it", () => {
    expect(receptionState(null, 10, at)).toBe("never");
    expect(receptionState("2026-11-30T02:55:00.000Z", 10, at)).toBe("ok");
    expect(receptionState("2026-11-30T02:50:00.000Z", 10, at)).toBe("late");
    expect(receptionState("2026-11-30T02:50:00.000Z", undefined, at)).toBe("ok");
  });
});
