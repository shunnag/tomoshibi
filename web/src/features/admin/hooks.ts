// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, type Schemas } from "../../api";
import { authKeys } from "../auth/hooks";

export type AdminUser = Schemas["AdminUser"];
export type SettingView = Schemas["SettingView"];
export type Backup = Schemas["Backup"];
export type ImportReport = Schemas["ImportReport"];

export const adminKeys = {
  users: ["adminUsers"] as const,
  usersPage: (q: string, page: number) => ["adminUsers", q, page] as const,
  settings: ["adminSettings"] as const,
  system: ["adminSystem"] as const,
  backups: ["adminBackups"] as const,
};

/** useAdminUsers lists users (plain substring search, 50 per page). */
export function useAdminUsers(q: string, page: number) {
  return useQuery({
    queryKey: adminKeys.usersPage(q, page),
    queryFn: ({ signal }) =>
      call("get", "/admin/users", { query: { q: q || undefined, page }, signal }),
    placeholderData: keepPreviousData,
  });
}

function useInvalidateUsers() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: adminKeys.users });
}

export function useCreateUser() {
  const done = useInvalidateUsers();
  return useMutation({
    mutationFn: (body: Schemas["AdminUserCreate"]) => call("post", "/admin/users", { body }),
    onSuccess: done,
  });
}

export function usePatchUser() {
  const done = useInvalidateUsers();
  return useMutation({
    mutationFn: ({ id, body }: { id: number; body: Schemas["AdminUserPatch"] }) =>
      call("patch", "/admin/users/{id}", { path: { id }, body }),
    onSuccess: done,
  });
}

export function useDeleteUser() {
  const done = useInvalidateUsers();
  return useMutation({
    mutationFn: (id: number) => call("delete", "/admin/users/{id}", { path: { id } }),
    onSuccess: done,
  });
}

export function useResetLink() {
  return useMutation({
    mutationFn: (id: number) => call("post", "/admin/users/{id}/reset-link", { path: { id } }),
  });
}

export function useCreateInvite() {
  return useMutation({
    mutationFn: (body: Schemas["InviteInput"]) => call("post", "/admin/invites", { body }),
  });
}

export function useAdminSettings() {
  return useQuery({
    queryKey: adminKeys.settings,
    queryFn: ({ signal }) => call("get", "/admin/settings", { signal }),
  });
}

/** usePatchSettings stores settings; the instance information is reloaded. */
export function usePatchSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Record<string, boolean | number | string | null>) =>
      call("patch", "/admin/settings", { body }),
    onSuccess: (list) => {
      qc.setQueryData(adminKeys.settings, list);
      void qc.invalidateQueries({ queryKey: authKeys.meta });
    },
  });
}

export function useSmtpTest() {
  return useMutation({
    mutationFn: (to: string) => call("post", "/admin/smtp/test", { body: { to } }),
  });
}

export function useSystem() {
  return useQuery({
    queryKey: adminKeys.system,
    queryFn: ({ signal }) => call("get", "/admin/system", { signal }),
  });
}

export function useBackups() {
  return useQuery({
    queryKey: adminKeys.backups,
    queryFn: ({ signal }) => call("get", "/admin/backups", { signal }),
  });
}

export function useCreateBackup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call("post", "/admin/backups"),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.backups });
      void qc.invalidateQueries({ queryKey: adminKeys.system });
    },
  });
}

export function useDeleteBackup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => call("delete", "/admin/backups/{name}", { path: { name } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.backups });
    },
  });
}

export function useImportChannels() {
  return useMutation({
    mutationFn: (body: Schemas["ChannelManifest"]) =>
      call("post", "/admin/import/channels", { body }),
  });
}

/** formatBytes writes a byte count with a binary unit. */
export function formatBytes(n: number, locale: string): string {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  const digits = i === 0 || v >= 100 ? 0 : 1;
  return (
    new Intl.NumberFormat(locale, { maximumFractionDigits: digits }).format(v) +
    " " +
    (units[i] ?? "B")
  );
}
