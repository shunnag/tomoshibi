// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useId, useMemo, type CSSProperties } from "react";
import { useSearchParams } from "react-router";
import { ErrorBoundary } from "../../../app/ErrorBoundary";
import { useTheme } from "../../../app/theme";
import { useDocumentTitle } from "../../../app/useDocumentTitle";
import { fmt, useT } from "../../../i18n";
import type { Messages } from "../../../i18n/ja";
import { ChartView } from "../ChartView";
import { chartLabel } from "../labels";
import { chartTypeSpecs, type ChartTypeSpec } from "../options";
import { stateColor } from "../palette";
import { isChartKind } from "../registry";
import type { ChartData, RowEditor } from "../types";
import photoUrl from "./photo.svg?no-inline";
import { benchData, benchMapData, makeSamples } from "./samples";
import styles from "./ChartSamplesPage.module.css";

/** Saves list edits in the page only (the samples are not stored anywhere). */
const localEditor: RowEditor = {
  save: () => new Promise((resolve) => setTimeout(resolve, 120)),
};

function Sample({
  spec,
  data,
  count,
  t,
}: {
  spec: ChartTypeSpec;
  data: ChartData;
  count: number;
  t: Messages;
}) {
  const id = useId();
  const name = chartLabel(t, spec.labelKey);
  const desc = (t.chartHelp.desc as Readonly<Record<string, string>>)[spec.type] ?? "";
  const fieldMode = (t.chartHelp as Readonly<Record<string, unknown>>)["fields." + spec.fieldMode];
  const label = fmt(t.charts.summary, {
    type: name,
    fields: data.series.map((s) => s.name).join(", ") || t.chartHelp.sample.channel,
    count,
  });
  if (!isChartKind(spec.type)) {
    return null;
  }
  return (
    <section className={styles.card} aria-labelledby={id} data-sample={spec.type}>
      <h2 id={id} className={styles.cardTitle}>
        {name}
      </h2>
      <p className={styles.desc}>{desc}</p>
      <div className={styles.box} data-type={spec.type}>
        <ErrorBoundary
          fallback={(retry) => (
            <p className={styles.failed} role="alert">
              {t.chart.error}{" "}
              <button type="button" className="small" onClick={retry}>
                {t.app.retry}
              </button>
            </p>
          )}
        >
          <ChartView kind={spec.type} data={data} ariaLabel={label} />
        </ErrorBoundary>
      </div>
      <details className={styles.opts}>
        <summary>{t.chartHelp.options}</summary>
        <p>
          <strong>{t.chartHelp.fields}: </strong>
          {typeof fieldMode === "string" ? fieldMode : ""}
        </p>
        <ul>
          {spec.options.map((o) => (
            <li key={o.key}>{chartLabel(t, o.labelKey)}</li>
          ))}
        </ul>
      </details>
    </section>
  );
}

function StateTable({ t }: { t: Messages }) {
  const id = useId();
  return (
    <section className={styles.states} aria-labelledby={id}>
      <h2 id={id}>{t.chartHelp.stateTitle}</h2>
      <p>{t.chartHelp.stateLead}</p>
      <ol className={styles.stateGrid}>
        {Array.from({ length: 64 }, (_, i) => (
          <li
            key={i}
            aria-label={fmt(t.chartHelp.stateCell, { n: i + 1 })}
            style={{ "--swatch": stateColor(i + 1) ?? "transparent" } as CSSProperties}
          >
            {i + 1}
          </li>
        ))}
      </ol>
    </section>
  );
}

/** Bench parses "12x3000" (tiles x points), bounded so that the page stays usable. */
function parseBench(v: string | null): { tiles: number; points: number } | null {
  const m = /^(\d{1,2})x(\d{1,5})$/.exec(v ?? "");
  if (!m) {
    return null;
  }
  return { tiles: Math.min(24, Number(m[1])), points: Math.min(20000, Number(m[2])) };
}

function Bench({
  tiles,
  points,
  kind,
  t,
}: {
  tiles: number;
  points: number;
  kind: "line" | "map";
  t: Messages;
}) {
  const theme = useTheme();
  const data = useMemo(
    () =>
      kind === "map"
        ? benchMapData(tiles, points, theme, t.chartHelp.sample.temperature)
        : benchData(tiles, points, theme, t.chartHelp.sample.temperature),
    [tiles, points, kind, theme, t],
  );
  return (
    <section aria-label={fmt(t.chartHelp.benchTitle, { tiles, points })}>
      <h1>{fmt(t.chartHelp.benchTitle, { tiles, points })}</h1>
      <p>{t.chartHelp.benchLead}</p>
      <ul className={styles.bench}>
        {data.map((d, i) => (
          <li key={i} className={styles.benchTile} data-bench={i}>
            <ChartView
              kind={kind}
              data={d}
              ariaLabel={fmt(t.charts.summary, {
                type: t.chartType[kind],
                fields: d.series[0]?.name ?? "",
                count: points,
              })}
            />
          </li>
        ))}
      </ul>
    </section>
  );
}

/**
 * ChartSamplesPage (/help/charts) shows every chart type of SPEC 4.7 with
 * built-in synthetic data, what each type is for and which settings it
 * has, and the colour table of the state display. "?bench=12x3000" draws
 * many line charts at once for the speed check.
 */
export function ChartSamplesPage() {
  const t = useT();
  const theme = useTheme();
  const [params] = useSearchParams();
  const bench = parseBench(params.get("bench"));
  useDocumentTitle(bench ? fmt(t.chartHelp.benchTitle, bench) : t.chartHelp.title);
  const samples = useMemo(() => makeSamples(t, theme, photoUrl), [t, theme]);
  if (bench) {
    const kind = params.get("kind") === "map" ? "map" : "line";
    return <Bench tiles={bench.tiles} points={bench.points} kind={kind} t={t} />;
  }
  return (
    <article className={styles.page}>
      <h1>{t.chartHelp.title}</h1>
      <p>{t.chartHelp.lead}</p>
      <p className="muted">{t.chartHelp.note}</p>
      <div className={styles.grid}>
        {chartTypeSpecs.map((spec) => {
          const d = samples.data[spec.type];
          if (!d) {
            return null;
          }
          return (
            <Sample
              key={spec.type}
              spec={spec}
              data={spec.type === "list" ? { ...d, edit: localEditor } : d}
              count={samples.counts[spec.type] ?? 0}
              t={t}
            />
          );
        })}
      </div>
      <StateTable t={t} />
    </article>
  );
}
