// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { lazy, Suspense, useMemo } from "react";
import { Loading } from "../../app/Loading";
import { useT } from "../../i18n";
import { buildBoxplotOption } from "./boxplot";
import { EChart } from "./EChart";
import { GaugeGrid } from "./GaugeGrid";
import { ListChart } from "./ListChart";
import { NumberTile } from "./NumberTile";
import { chartKinds, isEChartKind, type ChartKind, type EChartKind } from "./registry";
import type { ChartData, ChartTheme } from "./types";
import { useChartTheme } from "./useChartTheme";

// The map tiles carry Leaflet: loaded only when a map is shown.
const MapChart = lazy(() => import("../map/MapChart").then((m) => ({ default: m.MapChart })));
const LocTile = lazy(() => import("../map/LocTile").then((m) => ({ default: m.LocTile })));
const PhotoTile = lazy(() => import("../map/PhotoTile").then((m) => ({ default: m.PhotoTile })));

function EChartView({
  kind,
  data,
  theme,
  ariaLabel,
}: {
  kind: EChartKind;
  data: ChartData;
  theme: ChartTheme;
  ariaLabel: string;
}) {
  const t = useT();
  const option = useMemo(
    () =>
      kind === "boxplot"
        ? buildBoxplotOption(data, theme, {
            min: t.charts.boxMin,
            q1: t.charts.boxQ1,
            median: t.charts.boxMedian,
            q3: t.charts.boxQ3,
            max: t.charts.boxMax,
          })
        : chartKinds[kind](data, theme),
    [kind, data, theme, t],
  );
  return <EChart option={option} ariaLabel={ariaLabel} />;
}

/**
 * ChartView draws chart data as the given kind. This is the component
 * contract of README.md: data in, theme from the page, accessible label
 * from the caller. Kinds drawn on one canvas use their option builder;
 * gauges, numbers, the list and the map tiles have their own components.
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
  if (isEChartKind(kind)) {
    return <EChartView kind={kind} data={data} theme={theme} ariaLabel={ariaLabel} />;
  }
  switch (kind) {
    case "gauge":
      return <GaugeGrid data={data} theme={theme} ariaLabel={ariaLabel} />;
    case "number":
      return <NumberTile data={data} ariaLabel={ariaLabel} />;
    case "list":
      return <ListChart data={data} ariaLabel={ariaLabel} />;
    case "map":
      return (
        <Suspense fallback={<Loading />}>
          <MapChart data={data} ariaLabel={ariaLabel} />
        </Suspense>
      );
    case "loc":
      return (
        <Suspense fallback={<Loading />}>
          <LocTile data={data} ariaLabel={ariaLabel} />
        </Suspense>
      );
    case "photo":
      return (
        <Suspense fallback={<Loading />}>
          <PhotoTile data={data} ariaLabel={ariaLabel} />
        </Suspense>
      );
  }
}
