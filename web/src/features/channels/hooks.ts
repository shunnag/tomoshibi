// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, type Schemas } from "../../api";

export type Channel = Schemas["Channel"];

export const channelKeys = {
  all: ["channels"] as const,
  one: (ch: number) => ["channel", ch] as const,
  keys: (ch: number) => ["channelKeys", ch] as const,
};

/** useChannels lists the user's channels. */
export function useChannels() {
  return useQuery({
    queryKey: channelKeys.all,
    queryFn: ({ signal }) => call("get", "/channels", { signal }),
  });
}

/** useChannel loads one channel. */
export function useChannel(ch: number) {
  return useQuery({
    queryKey: channelKeys.one(ch),
    queryFn: ({ signal }) => call("get", "/channels/{ch}", { path: { ch }, signal }),
  });
}

/** useCreateChannel creates a channel (keys and default board included). */
export function useCreateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call("post", "/channels"),
    onSuccess: (c) => {
      qc.setQueryData(channelKeys.one(c.id), c);
      void qc.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}

/**
 * keysQuery reveals the channel keys (GET /channels/{ch}/keys). They are
 * fetched only on request and dropped from memory five minutes after the
 * page no longer uses them.
 */
export function keysQuery(ch: number) {
  return {
    queryKey: channelKeys.keys(ch),
    queryFn: () => call("get", "/channels/{ch}/keys", { path: { ch } }),
    staleTime: Infinity,
    gcTime: 5 * 60_000,
  };
}

/** useChannelKeys observes revealed keys without fetching them. */
export function useChannelKeys(ch: number) {
  return useQuery({ ...keysQuery(ch), enabled: false });
}

/** displayName is a channel's name cut to 20 characters (SPEC 4.4), or "". */
export function displayName(name: string): string {
  const chars = Array.from(name);
  return chars.length > 20 ? chars.slice(0, 20).join("") + "…" : name;
}
