// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useId, useMemo, useState } from "react";
import { Loading } from "../../app/Loading";
import { useTheme } from "../../app/theme";
import { fmt, useLocale, useT } from "../../i18n";
import { ChartView, fieldColor, isChartKind, type ChartData } from "../charts";
import { today } from "../channels/exportUrl";
import { chartN, chartTitle, fieldLabel, isDateMode, shownFields, type Chart } from "./layout";
import { useLiveSeries } from "./useLiveSeries";
import styles from "./BoardPage.module.css";

/**
 * ChartTile is one board tile: a header with the title and the viewer
 * controls of SPEC 4.5 (count mode "<" [n] ">", or a date picker), and
 * the chart. Controls are not saved and work for anonymous viewers.
 */
export function ChartTile({ chart, poll }: { chart: Chart; poll: { minS: number; maxS: number } }) {
  const t = useT();
  const [locale] = useLocale();
  const theme = useTheme();
  const titleId = useId();
  const dateMode = isDateMode(chart);
  const [n, setN] = useState(() => chartN(chart));
  const [nText, setNText] = useState(() => String(chartN(chart)));
  const [skip, setSkip] = useState(0);
  const [date, setDate] = useState(() => (dateMode ? today() : ""));
  const live = dateMode ? date === today() : skip === 0;
  // Tiles that have no drawing yet (location and photo tiles, types not
  // registered) say so and read no data.
  const drawable = chart.infotype === "data" && isChartKind(chart.type);
  const series = useLiveSeries(
    chart.id,
    { n, skip, date },
    live && drawable && !chart.channelMissing,
    poll,
  );
  const fields = shownFields(chart);
  const title = chartTitle(chart, t);

  const data: ChartData = useMemo(() => {
    const rows = [...(series.data?.rows ?? [])].reverse();
    return {
      series: fields.map((f) => ({
        key: "d" + String(f.n),
        name: fieldLabel(chart, f.n, t),
        color: fieldColor(chart.fields?.[f.n - 1]?.color, f.n, theme),
        axis: f.axis,
        points: rows.flatMap((r) => {
          const v = r.values["d" + String(f.n)];
          return v === undefined ? [] : [[r.ts, v] as const];
        }),
      })),
    };
  }, [series.data, fields, chart, t, theme]);

  const count = series.data?.rows?.length ?? 0;
  const newest = series.data?.rows?.[0];
  const summary =
    fmt(t.chart.summary, { fields: data.series.map((s) => s.name).join(", "), count }) +
    (newest
      ? " " +
        fmt(t.chart.latest, {
          value: data.series
            .map((s) => {
              const v = newest.values[s.key];
              return v === undefined ? "" : s.name + " " + String(v);
            })
            .filter(Boolean)
            .join(", "),
          time: new Date(newest.ts).toLocaleString(locale),
        })
      : "");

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
  } else if (!drawable || !isChartKind(chart.type)) {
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
  } else if (count === 0) {
    body = <p className={styles.tileNote}>{t.chart.noData}</p>;
  } else {
    body = <ChartView kind={chart.type} data={data} ariaLabel={title + ": " + summary} />;
  }

  return (
    <article className={styles.tileInner} aria-labelledby={titleId}>
      <header className={styles.tileHead}>
        <h2 id={titleId} className={styles.tileTitle} title={chart.name || undefined}>
          {title}
        </h2>
        {live && !chart.channelMissing && (
          <span className={styles.live} title={t.chart.live}>
            <span className="visually-hidden">{t.chart.live}</span>
          </span>
        )}
        {!chart.channelMissing &&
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
