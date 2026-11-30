// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMemo } from "react";
import { EChart } from "./EChart";
import { chartKinds, type ChartKind } from "./registry";
import type { ChartData } from "./types";
import { useChartTheme } from "./useChartTheme";

/**
 * ChartView draws chart data as the given kind. This is the component
 * contract later chart types extend (README.md): data in, theme from the
 * page, accessible label from the caller.
 */
export function ChartView({
  kind,
  data,
  ariaLabel,
}: {
  kind: ChartKind;
  data: ChartData;
  ariaLabel: string;
}) {
  const theme = useChartTheme();
  const option = useMemo(() => chartKinds[kind](data, theme), [kind, data, theme]);
  return <EChart option={option} ariaLabel={ariaLabel} />;
}
