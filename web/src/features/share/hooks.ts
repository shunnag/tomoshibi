// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, type Schemas } from "../../api";

export type Share = Schemas["BoardShare"];
export type KioskLink = Schemas["KioskLink"];

export const shareKeys = {
  share: (id: number) => ["boardShare", id] as const,
  kiosk: (id: number) => ["kioskLinks", id] as const,
};

/** useShare loads the sharing state of a board (owner or administrator). */
export function useShare(id: number) {
  return useQuery({
    queryKey: shareKeys.share(id),
    queryFn: ({ signal }) => call("get", "/boards/{id}/share", { path: { id }, signal }),
  });
}

/** useSetVisibility publishes or unpublishes a board. */
export function useSetVisibility(id: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (visibility: Share["visibility"]) =>
      call("put", "/boards/{id}/share", { path: { id }, body: { visibility } }),
    onSuccess: (s) => {
      qc.setQueryData(shareKeys.share(id), s);
      // The board settings page and the board lists show the visibility too.
      void qc.invalidateQueries({ queryKey: ["board", id] });
      void qc.invalidateQueries({ queryKey: ["boards"] });
      void qc.invalidateQueries({ queryKey: ["gallery"] });
    },
  });
}

/** useKioskLinks lists the kiosk links of a board. */
export function useKioskLinks(id: number) {
  return useQuery({
    queryKey: shareKeys.kiosk(id),
    queryFn: ({ signal }) => call("get", "/boards/{id}/kiosk-links", { path: { id }, signal }),
  });
}

/** useCreateKioskLink adds a kiosk link; its URL is in the result only. */
export function useCreateKioskLink(id: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["KioskLinkInput"]) =>
      call("post", "/boards/{id}/kiosk-links", { path: { id }, body }),
    onSettled: () => qc.invalidateQueries({ queryKey: shareKeys.kiosk(id) }),
  });
}

/** useRevokeKioskLink revokes a kiosk link. */
export function useRevokeKioskLink(board: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => call("delete", "/kiosk-links/{id}", { path: { id } }),
    onSettled: () => qc.invalidateQueries({ queryKey: shareKeys.kiosk(board) }),
  });
}

/** absoluteUrl completes a path with the page's origin. */
export function absoluteUrl(pathOrUrl: string, origin: string): string {
  return /^https?:\/\//.test(pathOrUrl) ? pathOrUrl : origin + pathOrUrl;
}

/** kioskState tells whether a kiosk link still works. */
export function kioskState(k: KioskLink, now: number): "active" | "revoked" | "expired" {
  if (k.revoked) {
    return "revoked";
  }
  if (k.expires && Date.parse(k.expires) <= now) {
    return "expired";
  }
  return "active";
}
