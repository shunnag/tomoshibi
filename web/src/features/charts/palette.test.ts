// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import field from "../../../../internal/palette/field.json";
import { fieldColor, fieldPalette } from "./palette";

describe("field palette", () => {
  it("matches internal/palette/field.json", () => {
    expect(fieldPalette).toEqual(field.colors);
  });

  it("maps indices and falls back to the field number", () => {
    expect(fieldColor("2", 1, "light")).toBe("#D55E00");
    expect(fieldColor(undefined, 3, "light")).toBe("#E69F00");
    expect(fieldColor("99", 8, "light")).toBe("#825023");
    expect(fieldColor("12", 1, "light")).toBe("#000000");
    expect(fieldColor("12", 1, "dark")).not.toBe("#000000");
  });
});
