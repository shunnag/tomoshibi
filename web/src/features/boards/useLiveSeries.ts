// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { boardKeys, fetchSeries } from "./hooks";
import { mergeSeries, nextPollDelay, type Series } from "./polling";

export interface Window {
  n: number;
  skip: number;
  /** Date mode: YYYY-MM-DD in the viewer's zone; "" = count mode. */
  date: string;
}

/**
 * useLiveSeries loads a tile's rows and, while the tile shows current data
 * (live), polls for rows newer than the newest held one (after_seq) on the
 * schedule of nextPollDelay, merging them into the window. A hidden tab
 * stops polling; becoming visible reloads the window (SPEC 4.6).
 */
export function useLiveSeries(
  chart: number,
  w: Window,
  live: boolean,
  poll: { minS: number; maxS: number },
) {
  const qc = useQueryClient();
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const key = boardKeys.data(chart, w.n, w.skip, w.date);
  const query = useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      fetchSeries(chart, w.date ? { date: w.date, tz, signal } : { n: w.n, skip: w.skip, signal }),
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
            ? { date: w.date, tz, afterSeq: data.lastSeq }
            : { n: w.n, afterSeq: data.lastSeq },
        );
        if (!stopped) {
          qc.setQueryData<Series>(key, (old) =>
            old ? mergeSeries(old, inc, w.date ? Infinity : w.n) : old,
          );
        }
      } catch {
        if (!stopped) {
          timer = setTimeout(() => void tick(), Math.min(poll.maxS, 60) * 1000);
        }
      }
    };
    const ts = (data.rows ?? []).map((r) => r.ts);
    timer = setTimeout(() => void tick(), nextPollDelay(ts, Date.now(), poll.minS, poll.maxS));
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
    // key is derived from chart and w; data changes after every poll.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [live, data, chart, w.n, w.skip, w.date, poll.minS, poll.maxS, qc, tz]);
  return query;
}
