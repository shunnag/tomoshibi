// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { heatPalette, heatStep } from "../charts/palette";
import type { ChartRow } from "../charts/types";

/** Located is a row that has a location. */
export type Located = ChartRow & { location: readonly [number, number] };

export function located(rows: readonly ChartRow[]): Located[] {
  return rows.filter(
    (r): r is Located =>
      !r.hidden &&
      r.location !== undefined &&
      Number.isFinite(r.location[0]) &&
      Number.isFinite(r.location[1]) &&
      Math.abs(r.location[1]) <= 90 &&
      Math.abs(r.location[0]) <= 180,
  );
}

/**
 * heatFieldOf picks the field that colours the markers (SPEC 4.7): the
 * chart's selected field if the located points carry it, otherwise the
 * lowest-numbered field present; undefined when none is.
 */
export function heatFieldOf(
  points: readonly Located[],
  selected: string | undefined,
): string | undefined {
  if (selected && points.some((p) => p.values[selected] !== undefined)) {
    return selected;
  }
  for (let n = 1; n <= 8; n++) {
    const k = "d" + String(n);
    if (points.some((p) => p.values[k] !== undefined)) {
      return k;
    }
  }
  return undefined;
}

/**
 * heatColors returns the marker colour of each point: the step of its
 * heat-field value between the minimum and maximum over the shown points,
 * or the middle step when there is no range or no value.
 */
export function heatColors(points: readonly Located[], field: string | undefined): string[] {
  const vals = field
    ? points.flatMap((p) => (p.values[field] === undefined ? [] : [p.values[field]]))
    : [];
  const min = Math.min(...vals);
  const max = Math.max(...vals);
  return points.map((p) => {
    const v = field ? p.values[field] : undefined;
    return heatPalette[heatStep(v, min, max)] ?? "#888888";
  });
}
