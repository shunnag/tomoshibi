// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { apiUrl } from "../../api";

export interface ExportChoice {
  /** All data, or the days start..end (inclusive). */
  all: boolean;
  start: string;
  end: string;
  /** local = the instance time zone (SPEC 4.8), utc = UTC. */
  time: "local" | "utc";
  hideColumn: boolean;
  spreadsheetSafe: boolean;
}

/** exportUrl is the address of GET /channels/{ch}/export.csv for a choice. */
export function exportUrl(ch: number, c: ExportChoice): string {
  return apiUrl(
    "/channels/{ch}/export.csv",
    { ch },
    {
      start: c.all ? undefined : c.start,
      end: c.all ? undefined : c.end,
      time: c.time,
      hide_column: c.hideColumn ? "true" : undefined,
      spreadsheet_safe: c.spreadsheetSafe ? "true" : undefined,
    },
  );
}

/** today is the viewer's local date as YYYY-MM-DD. */
export function today(now = new Date()): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return String(now.getFullYear()) + "-" + p(now.getMonth() + 1) + "-" + p(now.getDate());
}
