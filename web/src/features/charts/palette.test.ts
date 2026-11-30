// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import field from "../../../../internal/palette/field.json";
import heat from "../../../../internal/palette/heat.json";
import state from "../../../../internal/palette/state.json";
import {
  fieldColor,
  fieldPalette,
  heatPalette,
  heatStep,
  stateColor,
  statePalette,
} from "./palette";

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

describe("state palette", () => {
  it("matches internal/palette/state.json", () => {
    expect(statePalette).toEqual(state.colors);
    expect(statePalette).toHaveLength(64);
  });

  it("floors values, wraps above 64 and draws nothing below 1", () => {
    expect(stateColor(1)).toBe(state.colors[0]);
    expect(stateColor(9.9)).toBe(state.colors[8]);
    expect(stateColor(64)).toBe(state.colors[63]);
    expect(stateColor(65)).toBe(state.colors[0]);
    expect(stateColor(128)).toBe(state.colors[63]);
    expect(stateColor(0)).toBeUndefined();
    expect(stateColor(0.99)).toBeUndefined();
    expect(stateColor(-3)).toBeUndefined();
    expect(stateColor(Number.NaN)).toBeUndefined();
    expect(stateColor(Number.POSITIVE_INFINITY)).toBeUndefined();
  });
});

describe("heat palette", () => {
  it("matches internal/palette/heat.json", () => {
    expect(heatPalette).toEqual(heat.colors);
    expect(heatPalette).toHaveLength(10);
  });

  it("splits the range into ten steps", () => {
    expect(heatStep(0, 0, 10)).toBe(0);
    expect(heatStep(0.99, 0, 10)).toBe(0);
    expect(heatStep(1, 0, 10)).toBe(1);
    expect(heatStep(9.99, 0, 10)).toBe(9);
    expect(heatStep(10, 0, 10)).toBe(9);
    expect(heatStep(-5, -5, 5)).toBe(0);
  });

  it("uses a middle step without a range or a value", () => {
    expect(heatStep(3, 3, 3)).toBe(5);
    expect(heatStep(undefined, 0, 10)).toBe(5);
  });
});
