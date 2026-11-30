// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Span arithmetic of the timeline and state charts (SPEC 4.7).

/**
 * onSpans returns the "on" spans of a field (timeline chart): a span
 * starts at the first sample >= threshold and ends at the next sample below
 * it, or at the last sample. Points are oldest first.
 */
export function onSpans(
  points: readonly (readonly [number, number])[],
  threshold: number,
): [number, number][] {
  const out: [number, number][] = [];
  let start: number | undefined;
  for (const [t, v] of points) {
    if (v >= threshold) {
      start ??= t;
    } else if (start !== undefined) {
      out.push([start, t]);
      start = undefined;
    }
  }
  const last = points[points.length - 1];
  if (start !== undefined && last) {
    out.push([start, last[0]]);
  }
  return out;
}

/**
 * stateSpans returns the spans of constant state (state chart): state =
 * floor(value); a span lasts from a sample until the state changes, the
 * last one until the last sample; states below 1 and non-finite values
 * are left out (nothing is drawn). [start, end, state], oldest first.
 */
export function stateSpans(
  points: readonly (readonly [number, number])[],
): [number, number, number][] {
  const out: [number, number, number][] = [];
  let cur: { start: number; state: number } | undefined;
  for (const [t, v] of points) {
    const s = Number.isFinite(v) ? Math.floor(v) : 0;
    if (cur?.state === s) {
      continue;
    }
    if (cur && cur.state >= 1) {
      out.push([cur.start, t, cur.state]);
    }
    cur = { start: t, state: s };
  }
  const last = points[points.length - 1];
  if (cur && cur.state >= 1 && last) {
    out.push([cur.start, last[0], cur.state]);
  }
  return out;
}
