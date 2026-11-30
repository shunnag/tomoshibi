// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { safeNext } from "./hooks";

describe("safeNext", () => {
  it("keeps same-origin paths", () => {
    expect(safeNext("/boards/1000000?x=1")).toBe("/boards/1000000?x=1");
  });
  it("refuses other origins", () => {
    for (const bad of [
      null,
      "",
      "https://example.invalid/",
      "//example.invalid/x",
      "/\\example.invalid",
      "boards",
    ]) {
      expect(safeNext(bad)).toBe("/channels");
    }
  });
});
