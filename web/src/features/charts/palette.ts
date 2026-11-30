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

/**
 * statePalette mirrors internal/palette/state.json (SPEC Appendix A.2):
 * index 0 is state 1. palette.test.ts keeps the two in step.
 */
export const statePalette: readonly string[] = [
  "#000000",
  "#0A0A0A",
  "#2A2A2A",
  "#4F4F4F",
  "#787878",
  "#A3A3A3",
  "#D0D0D0",
  "#FFFFFF",
  "#F90F0D",
  "#FB8900",
  "#F9EA00",
  "#17BF00",
  "#00EBEB",
  "#104AEE",
  "#952EE2",
  "#FF61B7",
  "#FFCBC2",
  "#FFE0C7",
  "#FDFAD0",
  "#CBEFC7",
  "#D3FAFA",
  "#BAD1FF",
  "#E0CBFB",
  "#FFD6EB",
  "#FFA192",
  "#FFC69A",
  "#FBF6A9",
  "#A1E29A",
  "#ACF6F5",
  "#85ACFD",
  "#C8A1F6",
  "#FFB5DB",
  "#FF6B5A",
  "#FFA963",
  "#FAF174",
  "#6CD163",
  "#78F1F0",
  "#4B80F7",
  "#AE6FED",
  "#FF8DC9",
  "#B90806",
  "#BA6400",
  "#B9AE00",
  "#0E8D00",
  "#00AEAE",
  "#0935B1",
  "#6D20A8",
  "#BE4687",
  "#7D0303",
  "#7E4200",
  "#7D7500",
  "#065E00",
  "#007575",
  "#042077",
  "#481271",
  "#802D5A",
  "#460101",
  "#462200",
  "#464100",
  "#023300",
  "#004141",
  "#010E42",
  "#26063E",
  "#481531",
];

/**
 * stateColor returns the colour of a state chart value (SPEC 4.7):
 * state = floor(value); 1..64 are entries 1..64, larger states wrap as
 * ((s - 1) mod 64) + 1; values below 1 and non-finite values draw nothing
 * (undefined).
 */
export function stateColor(value: number): string | undefined {
  if (!Number.isFinite(value)) {
    return undefined;
  }
  const s = Math.floor(value);
  if (s < 1) {
    return undefined;
  }
  return statePalette[(s - 1) % 64];
}

/**
 * heatPalette mirrors internal/palette/heat.json (SPEC Appendix A.3): ten
 * steps from cold (0) to hot (9).
 */
export const heatPalette: readonly string[] = [
  "#193BA1",
  "#006A9C",
  "#0097AD",
  "#00C5B8",
  "#38E59F",
  "#A0E971",
  "#E2DF41",
  "#F2B100",
  "#EB7D05",
  "#D95544",
];

/**
 * heatStep is the heat step 0..9 of value v between the minimum and the
 * maximum of the shown points (SPEC 4.7 map): min(9, floor((v - min) /
 * (max - min) * 10)); 5 when min = max or a value is missing.
 */
export function heatStep(v: number | undefined, min: number, max: number): number {
  if (v === undefined || !Number.isFinite(v) || !(max > min)) {
    return 5;
  }
  return Math.max(0, Math.min(9, Math.floor(((v - min) / (max - min)) * 10)));
}
