// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { escapeHtml, graticuleStep, parseCenter } from "./LocationPicker";

describe("location picker helpers", () => {
  it("escapes the stored attribution", () => {
    expect(escapeHtml('<img src=x onerror="a()"> & ©')).toBe(
      "&#60;img src=x onerror=&#34;a()&#34;&#62; &#38; ©",
    );
  });

  it("reads the default centre lat,lng", () => {
    expect(parseCenter("10.5, 20.25")).toEqual([10.5, 20.25]);
    expect(parseCenter("")).toBeNull();
    expect(parseCenter("95,0")).toBeNull();
    expect(parseCenter("north")).toBeNull();
  });

  it("chooses a grid spacing with at least four lines", () => {
    expect(graticuleStep(170)).toBe(30);
    expect(graticuleStep(4)).toBe(1);
    expect(graticuleStep(0.05)).toBe(0.01);
  });
});
