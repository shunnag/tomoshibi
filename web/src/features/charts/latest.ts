// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { SeriesInput } from "./types";

/**
 * latest returns the latest value of a field and its time: the value in the
 * newest loaded point that has it (SPEC 4.7; hidden rows never reach the
 * series). Points are oldest first.
 */
export function latest(s: SeriesInput): { value: number; ts: number } | undefined {
  const p = s.points[s.points.length - 1];
  return p ? { value: p[1], ts: p[0] } : undefined;
}
