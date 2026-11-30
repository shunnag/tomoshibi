// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, type Schemas } from "../../api";
import { fmt } from "../../i18n";
import type { Messages } from "../../i18n/ja";

export type Target = Schemas["NotifyTarget"];
export type TargetInput = Schemas["NotifyTargetInput"];
export type TargetPatch = Schemas["NotifyTargetPatch"];

export const notifyKeys = {
  all: ["notifyTargets"] as const,
  log: (id: number) => ["notifyLog", id] as const,
};

/** useTargets lists the user's notification targets. */
export function useTargets() {
  return useQuery({
    queryKey: notifyKeys.all,
    queryFn: ({ signal }) => call("get", "/notify-targets", { signal }),
  });
}

/** useSaveTarget adds a target (id undefined) or changes one. */
export function useSaveTarget() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { id?: number; body: TargetInput | TargetPatch }) =>
      v.id === undefined
        ? call("post", "/notify-targets", { body: v.body as TargetInput })
        : call("patch", "/notify-targets/{id}", { path: { id: v.id }, body: v.body }),
    onSettled: () => qc.invalidateQueries({ queryKey: notifyKeys.all }),
  });
}

/** useDeleteTarget removes a target. */
export function useDeleteTarget() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => call("delete", "/notify-targets/{id}", { path: { id } }),
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: notifyKeys.all }),
        qc.invalidateQueries({ queryKey: ["monitors"] }),
      ]),
  });
}

/** useTestTarget sends the test message and refreshes the delivery log. */
export function useTestTarget() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => call("post", "/notify-targets/{id}/test", { path: { id } }),
    onSettled: (_r, _e, id) => qc.invalidateQueries({ queryKey: notifyKeys.log(id) }),
  });
}

/** useTargetLog loads the delivery log of a target while it is shown. */
export function useTargetLog(id: number, enabled: boolean) {
  return useQuery({
    queryKey: notifyKeys.log(id),
    queryFn: ({ signal }) => call("get", "/notify-targets/{id}/log", { path: { id }, signal }),
    enabled,
    refetchInterval: enabled ? 10_000 : false,
  });
}

/** targetLabel is the target's name, or "target <id>". */
export function targetLabel(t: Pick<Target, "id" | "name">, m: Messages): string {
  return t.name || fmt(m.notifyPage.untitled, { id: t.id });
}

const serviceKeys = {
  slack: "serviceSlack",
  webhook: "serviceWebhook",
  email: "serviceEmail",
  line: "serviceLine",
  LINE: "serviceLINE",
} as const;

/** serviceLabel words a delivery method. */
export function serviceLabel(service: Target["service"], m: Messages): string {
  return m.notifyPage[serviceKeys[service]];
}
