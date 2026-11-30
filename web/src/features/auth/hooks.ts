// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, isStatus, type Schemas } from "../../api";

export const authKeys = {
  meta: ["meta"] as const,
  session: ["session"] as const,
};

/** useMeta loads the instance information (setup flag, limits, map). */
export function useMeta() {
  return useQuery({
    queryKey: authKeys.meta,
    queryFn: ({ signal }) => call("get", "/meta", { signal }),
    staleTime: 60_000,
  });
}

/** useSession loads the current session; null when not logged in. */
export function useSession() {
  return useQuery({
    queryKey: authKeys.session,
    queryFn: async ({ signal }) => {
      try {
        return await call("get", "/session", { signal });
      } catch (err) {
        if (isStatus(err, 401)) {
          return null;
        }
        throw err;
      }
    },
    staleTime: 30_000,
  });
}

/** useLogin logs in; the cache of a previous user is dropped. */
export function useLogin() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["LoginRequest"]) => call("post", "/session", { body }),
    onSuccess: (session) => {
      qc.removeQueries();
      qc.setQueryData(authKeys.session, session);
    },
  });
}

/** useLogout ends the session and forgets every cached answer. */
export function useLogout() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      try {
        await call("delete", "/session");
      } catch (err) {
        if (!isStatus(err, 401)) {
          throw err;
        }
      }
    },
    onSettled: () => {
      qc.removeQueries();
      qc.setQueryData(authKeys.session, null);
    },
  });
}

/** useSetup creates the instance owner, who is logged in afterwards. */
export function useSetup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["SetupRequest"]) => call("post", "/setup", { body }),
    onSuccess: async () => {
      qc.removeQueries();
      await Promise.all([
        qc.query({ queryKey: authKeys.meta, queryFn: () => call("get", "/meta") }),
        qc.invalidateQueries({ queryKey: authKeys.session }),
      ]);
    },
  });
}

/**
 * safeNext returns a same-origin path for the "next" parameter, or the
 * fallback: absolute URLs and protocol-relative paths are refused.
 */
export function safeNext(next: string | null, fallback = "/channels"): string {
  if (!next?.startsWith("/") || next.startsWith("//") || next.startsWith("/\\")) {
    return fallback;
  }
  return next;
}
