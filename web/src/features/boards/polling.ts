// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { Schemas } from "../../api";

export type Series = Schemas["Series"] & { fetchedAt?: number };
export type Row = Schemas["Point"];

/**
 * nextPollDelay is the wait in milliseconds before the next incremental
 * poll of a tile (SPEC 4.6): the sender's period is estimated as the
 * median of the intervals between the newest timestamps; the poll is
 * placed one second after the next expected arrival. A sender that is
 * overdue is polled less often the longer it stays silent. Without an
 * estimate (fewer than two distinct times) the wait is the age of the
 * newest row: a channel that just received its first point is polled at
 * the fast bound and slows down while nothing follows; without rows the
 * slow bound is used. The result stays within minS..maxS.
 */
export function nextPollDelay(
  timestamps: readonly number[],
  now: number,
  minS: number,
  maxS: number,
): number {
  const lo = Math.max(1, minS) * 1000;
  const hi = Math.max(lo, maxS * 1000);
  const ts = [...timestamps].sort((a, b) => a - b).slice(-11);
  const gaps: number[] = [];
  for (let i = 1; i < ts.length; i++) {
    const g = (ts[i] ?? 0) - (ts[i - 1] ?? 0);
    if (g > 0) {
      gaps.push(g);
    }
  }
  if (gaps.length === 0) {
    const newest = ts[ts.length - 1];
    return newest === undefined ? hi : Math.min(hi, Math.max(lo, now - newest));
  }
  gaps.sort((a, b) => a - b);
  const mid = Math.floor(gaps.length / 2);
  const period = gaps.length % 2 ? (gaps[mid] ?? 0) : ((gaps[mid - 1] ?? 0) + (gaps[mid] ?? 0)) / 2;
  const last = ts[ts.length - 1] ?? now;
  let wait = last + period - now + 1000;
  if (wait < 0) {
    // Overdue: wait as long as the sender has been silent past its period.
    wait = now - (last + period);
  }
  return Math.min(hi, Math.max(lo, wait));
}

/**
 * mergeSeries adds the rows of an incremental read to a window: rows are
 * keyed by (ts, seq), so a repeated row is kept once and a late row (an
 * older created time) lands in its place; the window keeps the newest n
 * rows, newest first, like the server. What the window read carried
 * besides rows (timeline thresholds, the location or photo of a tile) is
 * kept: an incremental read may leave it out.
 */
export function mergeSeries(prev: Series, inc: Series, n: number, now = Date.now()): Series {
  const byKey = new Map<string, Row>();
  for (const r of [...(prev.rows ?? []), ...(inc.rows ?? [])]) {
    byKey.set(String(r.ts) + ":" + String(r.seq), r);
  }
  const rows = [...byKey.values()].sort((a, b) => b.ts - a.ts || b.seq - a.seq).slice(0, n);
  return {
    ...prev,
    thresholds: inc.thresholds ?? prev.thresholds,
    rows,
    lastSeq: Math.max(prev.lastSeq, inc.lastSeq),
    fetchedAt: now,
  };
}
