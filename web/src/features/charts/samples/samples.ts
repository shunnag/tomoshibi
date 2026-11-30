// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Synthetic data of the chart samples page (/help/charts): deterministic
// (a seeded generator and a fixed day), made up in the browser, never
// stored. Coordinates are synthetic (CLEANROOM.md).
import type { Theme } from "../../../app/theme";
import type { Messages } from "../../../i18n/ja";
import { fieldColor } from "../palette";
import type { ChartData, ChartRow, FieldLabel, SeriesInput } from "../types";

/** mulberry32: a small seeded generator, so that every run looks the same. */
function random(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const minute = 60_000;
const hour = 60 * minute;

/** The sample day: 30 November 2026, local time. */
export function sampleDay(): number {
  return new Date(2026, 10, 30, 0, 0, 0).getTime();
}

const round = (v: number, d = 1) => Math.round(v * 10 ** d) / 10 ** d;

/** temperature of the sample day at a time (a daily wave). */
function temperature(ts: number, rnd: () => number): number {
  const h = new Date(ts).getHours() + new Date(ts).getMinutes() / 60;
  return round(14 + 6 * Math.sin(((h - 9) / 24) * 2 * Math.PI) + (rnd() - 0.5) * 0.8);
}

function humidity(temp: number, rnd: () => number): number {
  return round(95 - temp * 2 + (rnd() - 0.5) * 3);
}

export interface Samples {
  data: Record<string, ChartData>;
  /** Number of points per sample, for the accessible labels. */
  counts: Record<string, number>;
}

/**
 * makeSamples builds the sample data of every chart type, with field names
 * in the page's language and field colours for the theme.
 */
export function makeSamples(t: Messages, theme: Theme, photo: string): Samples {
  const s = t.chartHelp.sample;
  const day = sampleDay();
  const color = (n: number) => fieldColor(undefined, n, theme);
  const series = (
    n: number,
    name: string,
    points: [number, number][],
    axis: 0 | 1 = 0,
  ): SeriesInput => ({
    key: "d" + String(n),
    name,
    color: color(n),
    axis,
    points,
  });
  const names = [s.temperature, s.humidity, s.rain, s.soil, s.tank, s.lux, s.mode, s.lamp];
  const fields: FieldLabel[] = names.map((name, i) => ({ name, color: color(i + 1) }));

  // Every 10 minutes over the day: temperature and humidity.
  let rnd = random(7);
  const tenMin = Array.from({ length: 144 }, (_, i) => day + i * 10 * minute);
  const temps = tenMin.map((ts) => [ts, temperature(ts, rnd)] as [number, number]);
  const hums = temps.map(([ts, v]) => [ts, humidity(v, rnd)] as [number, number]);
  const comments: [number, string][] = [
    [day + 8 * hour, s.windowOpen],
    [day + 15 * hour + 30 * minute, s.cleaned],
  ];
  const line: ChartData = {
    series: [series(1, s.temperature, temps), series(2, s.humidity, hums, 1)],
    axes: { left: {}, right: { min: 0, max: 100 } },
    comments,
  };

  rnd = random(11);
  const hourly = Array.from({ length: 24 }, (_, i) => day + i * hour + 30 * minute);
  const smooth: ChartData = {
    series: [
      series(
        1,
        s.temperature,
        hourly.map((ts) => [ts, temperature(ts, rnd)]),
      ),
    ],
  };

  rnd = random(13);
  const rain = hourly.map((ts, i) => {
    const shower = (i >= 5 && i <= 8) || (i >= 16 && i <= 18);
    return [ts, shower ? round(rnd() * 6 + 0.5) : i === 12 ? 0.5 : 0] as [number, number];
  });
  const column: ChartData = { series: [series(3, s.rain, rain)] };

  rnd = random(17);
  const daytime = (i: number) => i >= 7 && i <= 22;
  const stacked: ChartData = {
    series: [
      series(
        1,
        s.light,
        hourly.map((ts, i) => [ts, daytime(i) ? round(0.3 + rnd() * 0.2, 2) : 0.05]),
      ),
      series(
        2,
        s.aircon,
        hourly.map((ts, i) => [ts, round(0.4 + Math.abs(Math.sin(i / 4)) * 1.2 + rnd() * 0.2, 2)]),
      ),
      series(
        3,
        s.outlet,
        hourly.map((ts, i) => [ts, round(0.2 + (daytime(i) ? 0.3 : 0) + rnd() * 0.15, 2)]),
      ),
    ],
  };

  const scatter: ChartData = {
    series: [series(1, s.temperature, temps, 0), series(2, s.humidity, hums, 1)],
  };

  // A walk through 60 synthetic places; the temperature colours them.
  rnd = random(19);
  const mapRows: ChartRow[] = Array.from({ length: 60 }, (_, i) => {
    const a = (i / 60) * 2 * Math.PI;
    const ts = day + 9 * hour + i * 5 * minute;
    return {
      ts,
      seq: i + 1,
      values: { d1: round(12 + i * 0.15 + rnd()), d2: round(60 + rnd() * 20) },
      location: [
        round(0.03 + 0.02 * Math.cos(a) + rnd() * 0.002, 5),
        round(0.02 + 0.012 * Math.sin(2 * a), 5),
      ] as const,
      ...(i === 30 ? { comment: s.windowOpen } : {}),
    };
  });
  const map: ChartData = {
    series: [
      series(
        1,
        s.temperature,
        mapRows.map((r) => [r.ts, r.values.d1 ?? 0]),
      ),
    ],
    rows: mapRows,
    fields,
    heatField: "d1",
  };

  // Equipment switched on and off, sampled every 5 minutes.
  rnd = random(23);
  const fiveMin = Array.from({ length: 288 }, (_, i) => day + i * 5 * minute);
  const onOff = (runs: [number, number][]) =>
    fiveMin.map((ts) => {
      const h = (ts - day) / hour;
      return [ts, runs.some(([a, b]) => h >= a && h < b) ? 1 : 0] as [number, number];
    });
  const timeline: ChartData = {
    series: [
      {
        ...series(
          1,
          s.pump,
          onOff([
            [6, 6.5],
            [12, 12.75],
            [18, 19],
          ]),
        ),
        threshold: 0.5,
      },
      {
        ...series(
          2,
          s.heater,
          onOff([
            [0, 5],
            [21, 24],
          ]),
        ),
        threshold: 0.5,
      },
      {
        ...series(
          3,
          s.fan,
          onOff([
            [9, 11],
            [13, 16.5],
          ]),
        ),
        threshold: 0.5,
      },
    ],
  };

  const latest = (n: number, name: string, v: number) => series(n, name, [[day + 12 * hour, v]]);
  const gauge: ChartData = {
    series: [latest(2, s.humidity, 62), latest(4, s.soil, 38), latest(5, s.tank, 86)],
    axes: { left: { min: 0, max: 100 } },
    zones: [
      { color: "green", from: 0, to: 60 },
      { color: "yellow", from: 60, to: 80 },
      { color: "red", from: 80, to: 100 },
    ],
  };
  const bar: ChartData = {
    series: [
      latest(2, s.humidity, 62),
      latest(4, s.soil, 38),
      latest(5, s.tank, 86),
      latest(6, s.lux, 45),
    ],
    axes: { left: { min: 0, max: 100 } },
  };
  const number: ChartData = {
    series: [latest(1, s.temperature, 21.4), latest(2, s.humidity, 62)],
  };

  rnd = random(29);
  const listRows: ChartRow[] = Array.from({ length: 30 }, (_, i) => {
    const ts = day + 10 * hour + i * 10 * minute;
    const temp = temperature(ts, rnd);
    return {
      ts,
      seq: 100 + i,
      values: { d1: temp, d2: humidity(temp, rnd) },
      ...(i % 3 === 0 ? { location: [0.03, 0.02] as const } : {}),
      ...(i === 4 ? { comment: s.windowOpen } : i === 21 ? { comment: s.cleaned } : {}),
      ...(i === 9 ? { hidden: true } : {}),
    };
  });
  const list: ChartData = {
    series: [series(1, s.temperature, []), series(2, s.humidity, [])],
    rows: listRows,
    fields,
  };

  // States change every hour or so; 0 (nothing) between runs.
  rnd = random(31);
  const state: ChartData = {
    series: [
      series(
        7,
        s.mode,
        hourly.map((ts, i) => [ts, i < 6 ? 0 : 9 + Math.floor(rnd() * 8)]),
      ),
      series(
        8,
        s.lamp,
        hourly.map((ts, i) => [ts, i % 5 === 4 ? 0 : 17 + Math.floor(i / 3)]),
      ),
    ],
  };

  // One summary per day for two weeks, stamped 23:59:59.
  rnd = random(37);
  const days = Array.from({ length: 14 }, (_, i) =>
    new Date(2026, 10, 17 + i, 23, 59, 59).getTime(),
  );
  const box = days.map((ts) => {
    const mid = 12 + rnd() * 6;
    const spread = 3 + rnd() * 4;
    return [
      ts,
      [mid - spread, mid - spread / 3, mid, mid + spread / 2, mid + spread].map((v) => round(v)),
    ] as const;
  });
  const boxplot: ChartData = {
    series: [0, 1, 2, 3, 4].map((k) =>
      series(
        k + 1,
        ["min", "Q1", "median", "Q3", "max"][k] ?? "",
        box.map(([ts, v]) => [ts, v[k] ?? 0]),
      ),
    ),
    comments: [[days[9] ?? 0, s.rainy]],
  };

  const data: Record<string, ChartData> = {
    line,
    smooth,
    column,
    stackedcolumn: stacked,
    scatter,
    map,
    timeline,
    gauge,
    bar,
    number,
    list,
    state,
    boxplot,
    loc: { series: [], location: [0.03, 0.02] },
    photo: { series: [], photo },
  };
  const counts: Record<string, number> = {};
  for (const [k, d] of Object.entries(data)) {
    counts[k] = d.rows?.length ?? d.series.reduce((n, x) => Math.max(n, x.points.length), 0);
  }
  return { data, counts };
}

/**
 * benchData is the data of the speed check: tiles x points, one field per
 * tile, one point a minute ending at the sample day's noon.
 */
export function benchData(tiles: number, points: number, theme: Theme, name: string): ChartData[] {
  const end = sampleDay() + 12 * hour;
  return Array.from({ length: tiles }, (_, k) => {
    const rnd = random(100 + k);
    let v = 20;
    const pts = Array.from({ length: points }, (_, i) => {
      v += (rnd() - 0.5) * 0.6;
      return [end - (points - 1 - i) * minute, round(v, 2)] as [number, number];
    });
    return {
      series: [
        {
          key: "d1",
          name: name + " " + String(k + 1),
          color: fieldColor(undefined, (k % 8) + 1, theme),
          axis: 0 as const,
          points: pts,
        },
      ],
    };
  });
}

/**
 * benchMapData is the map variant of the speed check: tiles maps of
 * points located rows each (a random walk around a synthetic place).
 */
export function benchMapData(
  tiles: number,
  points: number,
  theme: Theme,
  name: string,
): ChartData[] {
  const end = sampleDay() + 12 * hour;
  return Array.from({ length: tiles }, (_, k) => {
    const rnd = random(200 + k);
    let lat = 0.02;
    let lng = 0.03;
    let v = 20;
    const rows: ChartRow[] = Array.from({ length: points }, (_, i) => {
      lat += (rnd() - 0.5) * 0.002;
      lng += (rnd() - 0.5) * 0.002;
      v += (rnd() - 0.5) * 0.6;
      return {
        ts: end - (points - 1 - i) * minute,
        seq: i + 1,
        values: { d1: round(v, 2) },
        location: [round(lng, 5), round(lat, 5)] as const,
      };
    });
    return {
      series: [
        {
          key: "d1",
          name: name + " " + String(k + 1),
          color: fieldColor(undefined, 1, theme),
          axis: 0 as const,
          points: rows.map((r) => [r.ts, r.values.d1 ?? 0] as [number, number]),
        },
      ],
      rows,
      fields: [{ name, color: fieldColor(undefined, 1, theme) }],
      heatField: "d1",
    };
  });
}
