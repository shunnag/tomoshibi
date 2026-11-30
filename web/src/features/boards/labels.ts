// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { Messages } from "../../i18n/ja";

/**
 * chartLabel resolves a label key of the chart option contract
 * (charts/options.ts: "chartType.line", "chartOpt.calc.none", ...) in the
 * flat chartLabels group of the dictionaries; an unknown key reads as
 * itself.
 */
export function chartLabel(t: Messages, key: string): string {
  const labels: Readonly<Record<string, string | undefined>> = t.chartLabels;
  return labels[key] ?? key;
}
