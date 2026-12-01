// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, type Schemas } from "../../api";
import { fmt } from "../../i18n";
import type { Messages } from "../../i18n/ja";

export type ChannelMonitors = Schemas["ChannelMonitors"];
export type AliveMonitor = Schemas["AliveMonitor"];
export type DataMonitor = Schemas["DataMonitor"];
export type DataMonitorInput = Schemas["DataMonitorInput"];

export const monitorKeys = {
  all: ["monitors"] as const,
};

/** useMonitors loads every channel of the user with its monitors (GET /monitors). */
export function useMonitors() {
  return useQuery({
    queryKey: monitorKeys.all,
    queryFn: ({ signal }) => call("get", "/monitors", { signal }),
    refetchInterval: 30_000,
  });
}

function useInvalidate() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: monitorKeys.all });
}

/** usePutAlive creates or changes the receive monitor of a channel. */
export function usePutAlive() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (v: { ch: number; body: Schemas["AliveMonitorInput"] }) =>
      call("put", "/channels/{ch}/monitors/alive", { path: { ch: v.ch }, body: v.body }),
    onSettled: invalidate,
  });
}

/** useDeleteAlive removes the receive monitor of a channel. */
export function useDeleteAlive() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (ch: number) => call("delete", "/channels/{ch}/monitors/alive", { path: { ch } }),
    onSettled: invalidate,
  });
}

/** useSaveRule adds a data-monitor rule (index undefined) or changes one. */
export function useSaveRule() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (v: { ch: number; index?: number; body: DataMonitorInput }) =>
      v.index === undefined
        ? call("post", "/channels/{ch}/monitors/data", { path: { ch: v.ch }, body: v.body })
        : call("patch", "/channels/{ch}/monitors/data/{index}", {
            path: { ch: v.ch, index: v.index },
            body: v.body,
          }),
    onSettled: invalidate,
  });
}

/** useDeleteRule removes a data-monitor rule. */
export function useDeleteRule() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (v: { ch: number; index: number }) =>
      call("delete", "/channels/{ch}/monitors/data/{index}", { path: v }),
    onSettled: invalidate,
  });
}

/** channelLabel is the channel's name, or "channel <id>". */
export function channelLabel(c: { channel: number; name: string }, t: Messages): string {
  return c.name || fmt(t.channels.untitled, { id: c.channel });
}

/** fieldName is the name of field dN of a channel, or dN. */
export function fieldName(fields: readonly { name: string }[], field: string): string {
  const n = Number.parseInt(field.slice(1), 10);
  const name = fields[n - 1]?.name;
  return name ? name + " (" + field + ")" : field;
}

const calcKeys = { avg: "calcAvg", min: "calcMin", max: "calcMax", sum: "calcSum" } as const;
const condKeys = {
  lt: "condLt",
  gt: "condGt",
  le: "condLe",
  ge: "condGe",
  eq: "condEq",
  ne: "condNe",
  in: "condIn",
  out: "condOut",
} as const;

/** calcText words an aggregate. */
export function calcText(calc: DataMonitor["calc"], t: Messages): string {
  return t.dataMonitors[calcKeys[calc]];
}

/** conditionText words the condition of a rule with its values. */
export function conditionText(r: Pick<DataMonitor, "eval" | "val1" | "val2">, t: Messages): string {
  return fmt(t.dataMonitors[condKeys[r.eval]], { v1: r.val1, v2: r.val2 });
}

/** ruleSummary words a whole rule ("the average of the latest 3 values of d1 is above 25"). */
export function ruleSummary(
  r: DataMonitor,
  fields: readonly { name: string }[],
  t: Messages,
): string {
  return fmt(t.dataMonitors.summary, {
    field: fieldName(fields, r.field),
    n: r.num,
    calc: calcText(r.calc, t),
    cond: conditionText(r, t),
  });
}

/**
 * receptionState tells whether data arrived within the interval of a receive
 * monitor (SPEC 4.11: "ok" while now < lastPost + interval, else "late").
 */
export function receptionState(
  lastPost: string | null,
  minutes: number | undefined,
  now: number,
): "ok" | "late" | "never" {
  if (!lastPost) {
    return "never";
  }
  if (minutes === undefined) {
    return "ok";
  }
  return now < Date.parse(lastPost) + minutes * 60_000 ? "ok" : "late";
}
