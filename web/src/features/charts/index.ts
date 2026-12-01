// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Feature folder "charts": chart renderers behind one component contract
// (README.md). Owner rule: one implementer per feature folder at a time.
// Shared code goes to src/app (shell), src/api (generated types, fetch
// helpers) or src/i18n.
export { ChartView } from "./ChartView";
export {
  chartKinds,
  isChartKind,
  isEChartKind,
  tileKinds,
  type ChartKind,
  type EChartKind,
  type TileKind,
} from "./registry";
export { fieldColor, fieldPalette, heatPalette, statePalette, stateColor } from "./palette";
export {
  aggregation,
  axisRanges,
  chartKindOf,
  gaugeZones,
  seriesParams,
  shownFields,
  toChartData,
  type ChartSource,
  type SeriesParams,
  type ToChartDataOptions,
} from "./data";
export { pointEditor } from "./editor";
export { chartLabel } from "./labels";
export {
  chartTypeSpec,
  chartTypeSpecs,
  type ChartTypeSpec,
  type FieldMode,
  type OptionField,
} from "./options";
export type {
  AxisRange,
  ChartData,
  ChartRow,
  ChartTheme,
  FieldLabel,
  GaugeZone,
  RowEditor,
  RowPatch,
  SeriesInput,
} from "./types";
