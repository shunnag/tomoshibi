// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import type { SeriesParams as ChartParams } from "../charts";
import { boardKeys, fetchSeries } from "./hooks";
import { mergeSeries, nextPollDelay, type Series } from "./polling";

export interface Window {
  n: number;
  skip: number;
  /** Date mode: YYYY-MM-DD in the viewer's zone; "" = count mode. */
  date: string;
}

/**
 * useLiveSeries loads a tile's window and, while the tile shows current
 * data (live), polls for rows newer than the newest held one (after_seq)
 * on the schedule of nextPollDelay (SPEC 4.6). Rows are merged into the
 * window; an aggregated window (params.agg) cannot take rows, so it is
 * read again when the poll finds new rows. A hidden tab stops polling;
 * becoming visible reloads the window.
 */
export function useLiveSeries(
  chart: number,
  w: Window,
  params: ChartParams,
  live: boolean,
  poll: { minS: number; maxS: number },
) {
  const qc = useQueryClient();
  const aggregated = params.agg !== undefined;
  const paramKey = JSON.stringify(params);
  const key = boardKeys.data(chart, w.n, w.skip, w.date, paramKey);
  const query = useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      fetchSeries(
        chart,
        w.date
          ? { date: w.date, chart: params, signal }
          : { n: w.n, skip: w.skip, chart: params, signal },
      ),
    staleTime: Infinity,
  });
  const data = query.data;
  useEffect(() => {
    if (!live || !data) {
      return;
    }
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tick = async () => {
      if (document.visibilityState === "hidden") {
        return; // resumed by the visibility handler
      }
      try {
        const inc = await fetchSeries(
          chart,
          w.date
            ? { date: w.date, afterSeq: data.lastSeq, chart: params }
            : { n: w.n, afterSeq: data.lastSeq, chart: params },
        );
        if (stopped) {
          return;
        }
        if (aggregated) {
          if ((inc.rows ?? []).length > 0) {
            void qc.invalidateQueries({ queryKey: key, exact: true });
          } else {
            timer = setTimeout(() => void tick(), delay());
          }
          return;
        }
        qc.setQueryData<Series>(key, (old) =>
          old ? mergeSeries(old, inc, w.date ? Infinity : w.n) : old,
        );
      } catch {
        if (!stopped) {
          timer = setTimeout(() => void tick(), Math.min(poll.maxS, 60) * 1000);
        }
      }
    };
    // The sender's period is estimated from the row times; an aggregated
    // window has buckets instead, whose start times give the next bucket.
    const delay = () => {
      const ts = aggregated
        ? (data.buckets ?? []).map((b) => b.ts)
        : (data.rows ?? []).map((r) => r.ts);
      return nextPollDelay(ts, Date.now(), poll.minS, poll.maxS);
    };
    timer = setTimeout(() => void tick(), delay());
    const onVisibility = () => {
      if (document.visibilityState === "visible") {
        void qc.invalidateQueries({ queryKey: key, exact: true });
      } else {
        clearTimeout(timer);
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      stopped = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
    // key and params are derived from chart, w and paramKey; data changes
    // after every poll.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [live, data, chart, w.n, w.skip, w.date, paramKey, aggregated, poll.minS, poll.maxS, qc]);
  return query;
}
