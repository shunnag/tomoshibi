// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { Messages } from "../../i18n/ja";

/**
 * chartLabel resolves a label key of the chart option contract
 * (options.ts: "chartType.line", "chartOpt.v0Min", "chartOpt.calc.none")
 * in a message dictionary. The part after the namespace is one key, dots
 * included, so that "chartOpt.calc" and "chartOpt.calc.none" both exist.
 * An unknown key is returned unchanged.
 */
export function chartLabel(t: Messages, labelKey: string): string {
  const dot = labelKey.indexOf(".");
  const ns = labelKey.slice(0, dot);
  const key = labelKey.slice(dot + 1);
  if (dot < 0 || (ns !== "chartType" && ns !== "chartOpt")) {
    return labelKey;
  }
  const dict = t[ns] as Readonly<Record<string, string>>;
  return Object.hasOwn(dict, key) ? (dict[key] ?? labelKey) : labelKey;
}
