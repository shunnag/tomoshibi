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

/** usePatchChannel changes channel settings (merge). */
export function usePatchChannel(ch: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["ChannelInput"]) =>
      call("patch", "/channels/{ch}", { path: { ch }, body }),
    onSuccess: (c) => {
      qc.setQueryData(channelKeys.one(ch), c);
      void qc.invalidateQueries({ queryKey: channelKeys.all });
      // Field names and colours appear on every chart of the channel.
      void qc.invalidateQueries({ queryKey: ["boardCharts"] });
    },
  });
}

/** useDeleteChannel deletes a channel with its data; charts stay without a channel. */
export function useDeleteChannel(ch: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call("delete", "/channels/{ch}", { path: { ch } }),
    onSuccess: () => {
      qc.removeQueries({ queryKey: channelKeys.one(ch) });
      qc.removeQueries({ queryKey: channelKeys.keys(ch) });
      void qc.invalidateQueries({ queryKey: channelKeys.all });
      void qc.invalidateQueries({ queryKey: ["boardCharts"] });
      void qc.invalidateQueries({ queryKey: ["boards"] });
    },
  });
}

/**
 * useRegenerateKey replaces the read or write key. The answer reveals both
 * keys; it replaces the revealed keys in the cache so that no page keeps
 * showing the old one.
 */
export function useRegenerateKey(ch: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (which: "read" | "write") =>
      call("post", "/channels/{ch}/keys/{which}/regenerate", { path: { ch, which } }),
    onSuccess: (keys) => {
      qc.setQueryData(channelKeys.keys(ch), keys);
      void qc.invalidateQueries({ queryKey: channelKeys.one(ch) });
      void qc.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}

/** useDeleteData deletes every data point of a channel. */
export function useDeleteData(ch: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call("delete", "/channels/{ch}/points", { path: { ch } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: channelKeys.one(ch) });
      void qc.invalidateQueries({ queryKey: channelKeys.all });
      void qc.invalidateQueries({ queryKey: ["chartData"] });
    },
  });
}

/** useSetDeviceKeys replaces the device keys of a channel. */
export function useSetDeviceKeys() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { ch: number; keys: string[] }) =>
      call("put", "/channels/{ch}/device-keys", {
        path: { ch: v.ch },
        body: { deviceKeys: v.keys },
      }),
    onSuccess: (_, v) => {
      void qc.invalidateQueries({ queryKey: channelKeys.one(v.ch) });
      void qc.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}

/** displayName is a channel's name cut to 20 characters (SPEC 4.4), or "". */
export function displayName(name: string): string {
  const chars = Array.from(name);
  return chars.length > 20 ? chars.slice(0, 20).join("") + "…" : name;
}
