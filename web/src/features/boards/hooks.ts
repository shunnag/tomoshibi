// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQuery } from "@tanstack/react-query";
import { call } from "../../api";
import type { Series } from "./polling";

export const boardKeys = {
  board: (id: number) => ["board", id] as const,
  charts: (id: number) => ["boardCharts", id] as const,
  data: (chart: number, n: number, skip: number, date: string) =>
    ["chartData", chart, n, skip, date] as const,
};

/** useBoard loads a board (readable without login when it is public). */
export function useBoard(id: number) {
  return useQuery({
    queryKey: boardKeys.board(id),
    queryFn: ({ signal }) => call("get", "/boards/{id}", { path: { id }, signal }),
  });
}

/**
 * useBoardCharts loads the tiles of a board. While a board has no charts
 * (a default board waiting for its first data, SPEC 4.5) the list is
 * polled: every pollMinS seconds for the first five minutes, then at the
 * slow bound.
 */
export function useBoardCharts(id: number, pollMinS: number, pollMaxS: number) {
  return useQuery({
    queryKey: boardKeys.charts(id),
    queryFn: ({ signal }) => call("get", "/boards/{id}/charts", { path: { id }, signal }),
    refetchInterval: (q) => {
      if (q.state.data?.length !== 0) {
        return false;
      }
      const fast = q.state.dataUpdateCount * pollMinS < 300;
      return (fast ? pollMinS : pollMaxS) * 1000;
    },
  });
}

export interface SeriesParams {
  n?: number;
  skip?: number;
  date?: string;
  tz?: string;
  afterSeq?: number;
  signal?: AbortSignal;
}

/** fetchSeries reads GET /charts/{id}/data. */
export async function fetchSeries(chart: number, p: SeriesParams): Promise<Series> {
  const s = await call("get", "/charts/{id}/data", {
    path: { id: chart },
    query: {
      n: p.n,
      skip: p.skip === 0 ? undefined : p.skip,
      date: p.date,
      tz: p.date ? p.tz : undefined,
      after_seq: p.afterSeq,
    },
    ...(p.signal ? { signal: p.signal } : {}),
  });
  return { ...s, fetchedAt: Date.now() };
}
