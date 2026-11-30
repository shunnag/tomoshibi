// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMemo } from "react";
import { fmt, useT } from "../../i18n";
import { EChart } from "./EChart";
import { formatValue } from "./format";
import { buildGaugeOption } from "./gauge";
import { latest } from "./latest";
import type { ChartData, ChartTheme, SeriesInput } from "./types";
import styles from "./Tiles.module.css";

function Gauge({ s, data, theme }: { s: SeriesInput; data: ChartData; theme: ChartTheme }) {
  const t = useT();
  const option = useMemo(
    () =>
      buildGaugeOption(s, theme, {
        ...(data.axes?.left?.min !== undefined ? { min: data.axes.left.min } : {}),
        ...(data.axes?.left?.max !== undefined ? { max: data.axes.left.max } : {}),
        ...(data.zones ? { zones: data.zones } : {}),
      }),
    [s, data.axes, data.zones, theme],
  );
  const label = fmt(t.charts.gaugeValue, {
    name: s.name,
    value: formatValue(latest(s)?.value ?? 0),
  });
  return (
    <div className={styles.gaugeCell}>
      <EChart option={option} ariaLabel={label} />
    </div>
  );
}

/**
 * GaugeGrid draws one meter per selected field (SPEC 4.7 gauge), laid out
 * in a grid that follows the tile's size.
 */
export function GaugeGrid({
  data,
  theme,
  ariaLabel,
}: {
  data: ChartData;
  theme: ChartTheme;
  ariaLabel: string;
}) {
  const n = data.series.length;
  return (
    <div
      className={styles.gauges}
      role="group"
      aria-label={ariaLabel}
      data-count={n > 4 ? "many" : String(n)}
    >
      {data.series.map((s) => (
        <Gauge key={s.key} s={s} data={data} theme={theme} />
      ))}
    </div>
  );
}
