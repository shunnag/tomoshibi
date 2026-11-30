// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { exportUrl, today } from "./exportUrl";

describe("exportUrl", () => {
  const base = {
    all: false,
    start: "2026-11-01",
    end: "2026-11-30",
    time: "local",
    hideColumn: false,
    spreadsheetSafe: false,
  } as const;
  it("sends the dates and the time format", () => {
    expect(exportUrl(1000000, base)).toBe(
      "/api/t1/channels/1000000/export.csv?start=2026-11-01&end=2026-11-30&time=local",
    );
  });
  it("omits the dates for all data and adds the options", () => {
    expect(
      exportUrl(7, { ...base, all: true, time: "utc", hideColumn: true, spreadsheetSafe: true }),
    ).toBe("/api/t1/channels/7/export.csv?time=utc&hide_column=true&spreadsheet_safe=true");
  });
});

describe("today", () => {
  it("formats the local date", () => {
    expect(today(new Date(2026, 0, 5, 23, 59))).toBe("2026-01-05");
  });
});
