// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useId, useMemo, useState } from "react";
import { Link } from "react-router";
import { Loading } from "../../app/Loading";
import { useTheme } from "../../app/theme";
import { fmt, useLocale, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import {
  ChartView,
  chartKindOf,
  chartLabel,
  isChartKind,
  pointEditor,
  seriesParams,
  toChartData,
  type ChartData,
} from "../charts";
import { chartTypeSpec } from "../charts/options";
import { today } from "../channels/exportUrl";
import { chartN, chartTitle, fieldLabel, isDateMode, type Chart } from "./layout";
import { useLiveSeries } from "./useLiveSeries";
import styles from "./BoardPage.module.css";

/** viewerZone is the IANA zone of the browser (day reads and aggregation buckets). */
function viewerZone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone;
}

/** hasData reports whether a tile has something to draw (per kind). */
export function hasData(kind: string, data: ChartData): boolean {
  switch (kind) {
    case "loc":
    case "photo":
      return true; // the tile itself says when the channel has no location or photo
    case "list":
    case "map":
      return (data.rows?.length ?? 0) > 0;
    default:
      return data.series.some((s) => s.points.length > 0);
  }
}

/**
 * tileSummary is the accessible description of a tile: its type, the
 * fields, the number of points (or buckets) and the latest values.
 */
export function tileSummary(
  t: Messages,
  kind: string,
  data: ChartData,
  locale: string,
  count: number,
): string {
  const type = chartLabel(t, "chartType." + kind);
  if (kind === "loc" || kind === "photo") {
    return type;
  }
  const head = fmt(t.charts.summary, {
    type,
    fields: data.series.map((s) => s.name).join(", ") || "-",
    count,
  });
  let newestTs = -Infinity;
  const values: string[] = [];
  for (const s of data.series) {
    const p = s.points[s.points.length - 1];
    if (p) {
      newestTs = Math.max(newestTs, p[0]);
      values.push(s.name + " " + String(p[1]));
    }
  }
  if (values.length === 0) {
    return head;
  }
  return (
    head +
    (head.endsWith("。") ? "" : " ") +
    fmt(t.chart.latest, {
      value: values.join(", "),
      time: new Date(newestTs).toLocaleString(locale),
    })
  );
}

/**
 * ChartTile is one board tile: a header with the title and the viewer
 * controls of SPEC 4.5 (count mode "<" [n] ">", or a date picker), and
 * the chart drawn by the charts package. Controls are not saved and work
 * for anonymous viewers. Location and photo tiles have no rows and no
 * controls. editable (the board's owner or an administrator) lets a list
 * tile edit comments and the hide flag.
 */
export function ChartTile({
  chart,
  poll,
  editable = false,
  expandHref,
}: {
  chart: Chart;
  poll: { minS: number; maxS: number };
  editable?: boolean;
  /** The single-tile page of this tile (shown as a link on the board). */
  expandHref?: string;
}) {
  const t = useT();
  const [locale] = useLocale();
  const theme = useTheme();
  const titleId = useId();
  const kind = chartKindOf(chart);
  const drawable = isChartKind(kind);
  const extrasOnly = kind === "loc" || kind === "photo";
  // Gauges, bars and numbers show the newest values: no paging or date.
  const paging = !extrasOnly && chartTypeSpec(kind)?.paging !== false;
  const dateMode = isDateMode(chart) && !extrasOnly;
  const [n, setN] = useState(() => chartN(chart));
  const [nText, setNText] = useState(() => String(chartN(chart)));
  const [skip, setSkip] = useState(0);
  const [date, setDate] = useState(() => (dateMode ? today() : ""));
  const live = !extrasOnly && (dateMode ? date === today() : skip === 0);
  const params = useMemo(() => seriesParams(chart, viewerZone()), [chart]);
  // Types without a drawing read no data and say so.
  const series = useLiveSeries(
    chart.id,
    { n, skip, date },
    params,
    live && drawable && !chart.channelMissing,
    poll,
  );
  const title = chartTitle(chart, t);
  const refetch = series.refetch;
  const edit = useMemo(
    () =>
      editable && kind === "list" ? pointEditor(chart.channel, () => void refetch()) : undefined,
    [editable, kind, chart.channel, refetch],
  );

  const data: ChartData = useMemo(
    () =>
      toChartData(chart, series.data, {
        theme,
        fieldName: (f) => fieldLabel(chart, f, t),
        ...(edit ? { edit } : {}),
      }),
    [chart, series.data, theme, t, edit],
  );
  const buckets = series.data?.buckets?.length ?? 0;
  const count = buckets > 0 ? buckets : (series.data?.rows?.length ?? 0);
  const summary = tileSummary(t, kind, data, locale, count);

  const applyN = () => {
    const v = Number.parseInt(nText, 10);
    if (Number.isInteger(v) && v >= 1) {
      setN(v);
      setSkip(0); // editing n starts again at the newest data
    } else {
      setNText(String(n));
    }
  };

  let body;
  if (chart.channelMissing) {
    body = <p className={styles.tileNote}>{t.chart.noChannel}</p>;
  } else if (!isChartKind(kind)) {
    body = <p className={styles.tileNote}>{t.boardPage.notDrawable}</p>;
  } else if (series.isPending) {
    body = <Loading label={t.chart.loading} />;
  } else if (series.isError) {
    body = (
      <p className={styles.tileNote} role="alert">
        {t.chart.error}{" "}
        <button type="button" className="small" onClick={() => void series.refetch()}>
          {t.app.retry}
        </button>
      </p>
    );
  } else if (!hasData(kind, data)) {
    body = <p className={styles.tileNote}>{t.chart.noData}</p>;
  } else {
    body = <ChartView kind={kind} data={data} ariaLabel={title + ": " + summary} />;
  }

  return (
    <article className={styles.tileInner} aria-labelledby={titleId}>
      <header className={styles.tileHead}>
        <h2 id={titleId} className={styles.tileTitle} title={chart.name || undefined}>
          {title}
        </h2>
        {expandHref && (
          <Link
            to={expandHref}
            className={styles.expand}
            aria-label={fmt(t.tilePage.open, { name: title })}
            title={fmt(t.tilePage.open, { name: title })}
          >
            <span aria-hidden="true">⤢</span>
          </Link>
        )}
        {live && drawable && !chart.channelMissing && (
          <span className={styles.live} title={t.chart.live}>
            <span className="visually-hidden">{t.chart.live}</span>
          </span>
        )}
        {!chart.channelMissing &&
          drawable &&
          paging &&
          (dateMode ? (
            <label className={styles.control}>
              <span className="visually-hidden">{t.chart.date}</span>
              <input
                type="date"
                value={date}
                onChange={(e) => {
                  setDate(e.target.value || today());
                }}
              />
            </label>
          ) : (
            <span className={styles.control}>
              <button
                type="button"
                className="small"
                aria-label={t.chart.older}
                onClick={() => {
                  setSkip(skip + n);
                }}
              >
                ‹
              </button>
              <label>
                <span className="visually-hidden">{t.chart.count}</span>
                <input
                  type="number"
                  min={1}
                  inputMode="numeric"
                  className={styles.nInput}
                  value={nText}
                  onChange={(e) => {
                    setNText(e.target.value);
                  }}
                  onBlur={applyN}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      applyN();
                    }
                  }}
                />
              </label>
              <button
                type="button"
                className="small"
                aria-label={t.chart.newer}
                disabled={skip === 0}
                onClick={() => {
                  setSkip(Math.max(0, skip - n));
                }}
              >
                ›
              </button>
            </span>
          ))}
      </header>
      <div className={styles.tileBody}>{body}</div>
    </article>
  );
}
