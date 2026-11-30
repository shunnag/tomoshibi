// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Feature folder "charts": chart renderers behind one component contract
// (README.md). Owner rule: one implementer per feature folder at a time.
// Shared code goes to src/app (shell), src/api (generated types, fetch
// helpers) or src/i18n.
export { ChartView } from "./ChartView";
export { chartKinds, isChartKind, type ChartKind } from "./registry";
export { fieldColor, fieldPalette } from "./palette";
export type { ChartData, ChartTheme, SeriesInput } from "./types";
