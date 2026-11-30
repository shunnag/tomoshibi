// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { ChartOption } from "./echarts";
import { formatValue } from "./format";
import { latest } from "./latest";
import type { ChartTheme, GaugeZone, SeriesInput } from "./types";

/** Zone colours: our own green, yellow and red, readable on both themes. */
export const zoneColors: Record<GaugeZone["color"], string> = {
  green: "#3AA55D",
  yellow: "#E5B32B",
  red: "#D9483B",
};

const priority: Record<GaugeZone["color"], number> = { green: 1, yellow: 2, red: 3 };

/**
 * gaugeBands turns the zones (percent of the range) into the colour stops
 * of a gauge arc: [end fraction, colour] from 0 to 1, the rest in the
 * neutral colour. Where zones overlap, red wins over yellow over green.
 * Zones without both ends or with max <= min are not drawn (SPEC 4.7).
 */
export function gaugeBands(zones: readonly GaugeZone[], neutral: string): [number, string][] {
  const valid = zones.filter(
    (z) => Number.isFinite(z.from) && Number.isFinite(z.to) && z.to > z.from,
  );
  const cuts = [
    ...new Set([
      0,
      1,
      ...valid.flatMap((z) => [z.from, z.to].map((p) => Math.min(1, Math.max(0, p / 100)))),
    ]),
  ].sort((a, b) => a - b);
  const out: [number, string][] = [];
  for (let i = 1; i < cuts.length; i++) {
    const a = cuts[i - 1] ?? 0;
    const b = cuts[i] ?? 1;
    const mid = ((a + b) / 2) * 100;
    let best: GaugeZone | undefined;
    for (const z of valid) {
      if (mid > z.from && mid < z.to && (!best || priority[z.color] > priority[best.color])) {
        best = z;
      }
    }
    const color = best ? zoneColors[best.color] : neutral;
    const prev = out[out.length - 1];
    if (prev?.[1] === color) {
      prev[0] = b;
    } else {
      out.push([b, color]);
    }
  }
  return out;
}

/**
 * buildGaugeOption draws one meter (SPEC 4.7 gauge) for one field: its
 * latest value (0 without data) on a dial from min to max (default
 * 0..100), the needle pegged at the ends, six major labels, the zones as
 * coloured arcs, the value and the field name below the hub.
 */
export function buildGaugeOption(
  s: SeriesInput,
  theme: ChartTheme,
  opts: { min?: number; max?: number; zones?: readonly GaugeZone[] },
): ChartOption {
  let min = opts.min ?? 0;
  let max = opts.max ?? 100;
  if (!(max > min)) {
    [min, max] = [0, 100];
  }
  const v = latest(s)?.value ?? 0;
  const pegged = Math.min(max, Math.max(min, v));
  return {
    animation: false,
    textStyle: { color: theme.text },
    series: [
      {
        type: "gauge",
        min,
        max,
        startAngle: 215,
        endAngle: -35,
        splitNumber: 5,
        radius: "92%",
        center: ["50%", "56%"],
        axisLine: { lineStyle: { width: 10, color: gaugeBands(opts.zones ?? [], theme.grid) } },
        axisTick: {
          splitNumber: 2,
          distance: 2,
          length: 5,
          lineStyle: { color: theme.muted, width: 1 },
        },
        splitLine: { distance: 2, length: 10, lineStyle: { color: theme.muted, width: 2 } },
        axisLabel: {
          distance: 14,
          color: theme.muted,
          fontSize: 10,
          formatter: (x: number) => formatValue(x),
        },
        pointer: { width: 6, length: "64%", itemStyle: { color: s.color } },
        anchor: {
          show: true,
          showAbove: true,
          size: 12,
          itemStyle: { color: theme.surface, borderColor: s.color, borderWidth: 3 },
        },
        title: { offsetCenter: [0, "72%"], color: theme.muted, fontSize: 12 },
        detail: {
          offsetCenter: [0, "42%"],
          color: theme.text,
          fontSize: 20,
          fontWeight: 600,
          valueAnimation: false,
          formatter: () => formatValue(v),
        },
        data: [{ value: pegged, name: s.name }],
      },
    ],
  };
}
