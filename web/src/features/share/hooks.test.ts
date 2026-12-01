// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { absoluteUrl, kioskState } from "./hooks";

describe("share helpers", () => {
  it("complete kiosk paths with the origin", () => {
    expect(absoluteUrl("/k/abc", "http://192.0.2.5:8080")).toBe("http://192.0.2.5:8080/k/abc");
    expect(absoluteUrl("https://t.example.invalid/k/abc", "http://x")).toBe(
      "https://t.example.invalid/k/abc",
    );
  });

  it("tell the state of a kiosk link", () => {
    const base = { id: 1, board: 2, label: "", created: "2026-11-30T00:00:00.000Z" };
    const now = Date.parse("2026-11-30T12:00:00Z");
    expect(kioskState({ ...base, expires: null, revoked: null }, now)).toBe("active");
    expect(kioskState({ ...base, expires: "2026-11-30T11:00:00.000Z", revoked: null }, now)).toBe(
      "expired",
    );
    expect(kioskState({ ...base, revoked: "2026-11-30T01:00:00.000Z" }, now)).toBe("revoked");
  });
});
