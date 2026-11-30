// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, type Schemas } from "../../api";
import type { Series } from "./polling";

export type Board = Schemas["Board"];
export type BoardInput = Schemas["BoardInput"];
export type ChartInput = Schemas["ChartInput"];
export type LayoutInput = Schemas["Layout"];

export const boardKeys = {
  board: (id: number) => ["board", id] as const,
  charts: (id: number) => ["boardCharts", id] as const,
  data: (chart: number, n: number, skip: number, date: string) =>
    ["chartData", chart, n, skip, date] as const,
  list: (scope: "my" | "members") => ["boards", scope] as const,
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

/** useBoards lists my boards or the boards shared with members. */
export function useBoards(scope: "my" | "members") {
  return useQuery({
    queryKey: boardKeys.list(scope),
    queryFn: ({ signal }) => call("get", "/boards", { query: { scope }, signal }),
  });
}

/** useCreateBoard creates a board of the user. */
export function useCreateBoard() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: BoardInput) => call("post", "/boards", { body }),
    onSuccess: (b) => {
      qc.setQueryData(boardKeys.board(b.id), b);
      void qc.invalidateQueries({ queryKey: ["boards"] });
    },
  });
}

/** usePatchBoard changes board settings (merge). */
export function usePatchBoard(id: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: BoardInput) => call("patch", "/boards/{id}", { path: { id }, body }),
    onSuccess: (b) => {
      qc.setQueryData(boardKeys.board(id), b);
      void qc.invalidateQueries({ queryKey: ["boards"] });
    },
  });
}

/** useDeleteBoard deletes a board with its charts. */
export function useDeleteBoard(id: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call("delete", "/boards/{id}", { path: { id } }),
    onSuccess: () => {
      qc.removeQueries({ queryKey: boardKeys.board(id) });
      qc.removeQueries({ queryKey: boardKeys.charts(id) });
      void qc.invalidateQueries({ queryKey: ["boards"] });
      void qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

/** saveLayout sends one move or resize gesture (PATCH /boards/{id}/layout). */
export function saveLayout(id: number, body: LayoutInput): Promise<Board> {
  return call("patch", "/boards/{id}/layout", { path: { id }, body });
}

/** useSaveChart creates a chart on a board or changes one. */
export function useSaveChart(board: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { id?: number; body: ChartInput }) =>
      v.id === undefined
        ? call("post", "/boards/{id}/charts", { path: { id: board }, body: v.body })
        : call("patch", "/charts/{id}", { path: { id: v.id }, body: v.body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: boardKeys.charts(board) });
      void qc.invalidateQueries({ queryKey: boardKeys.board(board) });
      void qc.invalidateQueries({ queryKey: ["chartData"] });
    },
  });
}

/** useDeleteChart deletes a chart of a board. */
export function useDeleteChart(board: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => call("delete", "/charts/{id}", { path: { id } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: boardKeys.charts(board) });
      void qc.invalidateQueries({ queryKey: boardKeys.board(board) });
    },
  });
}
