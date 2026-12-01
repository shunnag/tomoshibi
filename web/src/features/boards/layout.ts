// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { Schemas } from "../../api";
import { fmt } from "../../i18n";
import type { Messages } from "../../i18n/ja";

export type Chart = Schemas["Chart"];

/** shownFields returns the fields a chart shows (d1..d8 "0" or "1") with their axis. */
export function shownFields(c: Chart): { n: number; axis: 0 | 1 }[] {
  const out: { n: number; axis: 0 | 1 }[] = [];
  for (let n = 1; n <= 8; n++) {
    const v = c.options["d" + String(n)];
    if (v === "0" || v === "1" || v === 0 || v === 1) {
      out.push({ n, axis: v === "1" || v === 1 ? 1 : 0 });
    }
  }
  return out;
}

/** chartN is the chart's n option (SPEC 2.7: number or numeric string; default 300). */
export function chartN(c: Chart): number {
  const v = c.options.n;
  const n = typeof v === "number" ? v : typeof v === "string" ? Number.parseInt(v, 10) : NaN;
  return Number.isInteger(n) && n >= 1 ? n : 300;
}

/** isDateMode reports the chart's date mode (datepick). */
export function isDateMode(c: Chart): boolean {
  const v = c.options.datepick;
  return v === true || v === "true";
}

/** fieldLabel is the name of field n of the chart's channel, or dN. */
export function fieldLabel(c: Chart, n: number, t: Messages): string {
  const name = c.fields?.[n - 1]?.name;
  if (name) {
    return name;
  }
  return c.fields ? "d" + String(n) : fmt(t.chart.fieldFallback, { n });
}

/**
 * chartTitle is the tile header: the chart name; else, for a chart of one
 * field (the default charts), that field's current name; else "chart <id>".
 * At most 20 characters are shown (SPEC 4.5).
 */
export function chartTitle(c: Chart, t: Messages): string {
  const fields = shownFields(c);
  let title = c.name;
  if (!title && fields.length === 1 && fields[0]) {
    title = fieldLabel(c, fields[0].n, t);
  }
  if (!title) {
    title = fmt(t.chart.untitled, { id: c.id });
  }
  const chars = Array.from(title);
  return chars.length > 20 ? chars.slice(0, 20).join("") + "…" : title;
}

/** tileOrder sorts tiles by (top, left), the single-column order of SPEC 4.5. */
export function tileOrder(charts: readonly Chart[]): Chart[] {
  return [...charts].sort((a, b) => a.top - b.top || a.left - b.left || a.id - b.id);
}

/** num reads an option that may be a number, a numeric string, "" or null (SPEC 2.7). */
function num(v: unknown): number {
  if (typeof v === "number") {
    return v;
  }
  return typeof v === "string" && v.trim() !== "" ? Number(v) : NaN;
}

/** tilePlacement returns the grid placement of a tile (12 columns, one height per board). */
export function tilePlacement(c: Chart, chartHeight: number) {
  const left = Math.min(Math.max(0, c.left), 10);
  const width = Math.min(Math.max(2, c.width), 12 - left);
  const z = num(c.options.zindex);
  const opacity = num(c.options.opacity);
  return {
    column: left + 1,
    span: width,
    row: Math.max(0, c.top) + 1,
    rows: Math.max(2, chartHeight),
    z: Number.isInteger(z) ? 10 + z : 10,
    opacity: Number.isFinite(opacity) && opacity >= 0 && opacity <= 1 ? opacity : 1,
  };
}
