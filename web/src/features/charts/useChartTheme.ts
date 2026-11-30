// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMemo } from "react";
import { useTheme, type Theme } from "../../app/theme";
import type { ChartTheme } from "./types";

function cssVar(name: string, fallback: string): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v || fallback;
}

/** readChartTheme reads the chart chrome colours of the theme now applied. */
function readChartTheme(mode: Theme): ChartTheme {
  return {
    mode,
    text: cssVar("--text", "#1d2125"),
    muted: cssVar("--chart-axis", "#5b636b"),
    grid: cssVar("--chart-grid", "#e3e6ea"),
    surface: cssVar("--surface", "#ffffff"),
  };
}

/** useChartTheme returns the chart colours, re-read when the theme changes. */
export function useChartTheme(): ChartTheme {
  const theme = useTheme();
  return useMemo(() => readChartTheme(theme), [theme]);
}
