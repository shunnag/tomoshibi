// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Time and number formatting shared by the chart builders and tiles. Times
// are epoch milliseconds shown in the viewer's local zone.

const pad = (n: number) => String(n).padStart(2, "0");

/** formatDateTime is "YYYY/MM/DD HH:mm:ss" in local time (SPEC 4.7 list). */
export function formatDateTime(ts: number): string {
  const d = new Date(ts);
  return (
    String(d.getFullYear()) +
    "/" +
    pad(d.getMonth() + 1) +
    "/" +
    pad(d.getDate()) +
    " " +
    pad(d.getHours()) +
    ":" +
    pad(d.getMinutes()) +
    ":" +
    pad(d.getSeconds())
  );
}

/** formatDate is "YYYY/MM/DD" in local time. */
export function formatDate(ts: number): string {
  return formatDateTime(ts).slice(0, 10);
}

const minute = 60_000;
const day = 86_400_000;

/**
 * timeLabel returns the label formatter of a time axis that spans the
 * given milliseconds: HH:mm:ss below ten minutes, HH:mm up to a day, the
 * date and time above a day (SPEC 4.7: the date is added when the span
 * exceeds one day), the date alone above two months.
 */
export function timeLabel(span: number): (ts: number) => string {
  return (ts: number) => {
    const d = new Date(ts);
    const hm = pad(d.getHours()) + ":" + pad(d.getMinutes());
    if (span <= 10 * minute) {
      return hm + ":" + pad(d.getSeconds());
    }
    if (span <= day) {
      return hm;
    }
    const md = String(d.getMonth() + 1) + "/" + String(d.getDate());
    if (span <= 62 * day) {
      return md + " " + hm;
    }
    return String(d.getFullYear()) + "/" + md;
  };
}

/**
 * formatValue prints a value without floating-point noise (at most seven
 * significant digits, as JavaScript writes numbers otherwise).
 */
export function formatValue(v: number | undefined | null): string {
  if (v === undefined || v === null || !Number.isFinite(v)) {
    return "";
  }
  return String(Number(v.toPrecision(7)));
}

/** span returns the time span covered by the points of all series. */
export function timeSpan(
  series: readonly { points: readonly (readonly [number, number])[] }[],
): number {
  let lo = Infinity;
  let hi = -Infinity;
  for (const s of series) {
    const first = s.points[0];
    const last = s.points[s.points.length - 1];
    if (first) {
      lo = Math.min(lo, first[0]);
    }
    if (last) {
      hi = Math.max(hi, last[0]);
    }
  }
  return hi > lo ? hi - lo : 0;
}
