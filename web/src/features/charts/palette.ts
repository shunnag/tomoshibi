// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { Theme } from "../../app/theme";

/**
 * fieldPalette mirrors internal/palette/field.json (SPEC Appendix A.1:
 * colour "1".."12" of a channel field); palette.test.ts keeps the two in
 * step. Index 0 is colour "1".
 */
export const fieldPalette: readonly string[] = [
  "#0072B2",
  "#D55E00",
  "#E69F00",
  "#7F36BC",
  "#009E73",
  "#56B4E9",
  "#CC79A7",
  "#825023",
  "#98CB46",
  "#44D4E2",
  "#F0E442",
  "#000000",
];

/** Colour 12 is black; on a dark background it is drawn light instead. */
const darkBlack = "#E8EAED";

/**
 * fieldColor returns the colour of field n (1..8) with the channel's colour
 * index ("1".."12"); an unknown index falls back to the field number.
 */
export function fieldColor(index: string | undefined, n: number, theme: Theme): string {
  const i = Number.parseInt(index ?? "", 10);
  const k = Number.isInteger(i) && i >= 1 && i <= 12 ? i : ((n - 1) % 12) + 1;
  const c = fieldPalette[k - 1] ?? "#888888";
  return theme === "dark" && c === "#000000" ? darkBlack : c;
}
