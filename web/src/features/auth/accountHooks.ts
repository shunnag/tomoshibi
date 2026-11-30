// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Account endpoints: profile, password, user key, sessions, sign-up,
// activation, password reset and invitations (DESIGN 10.2, 11.2).
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { call, type Schemas } from "../../api";
import { authKeys } from "./hooks";

export const accountKeys = {
  sessions: ["mySessions"] as const,
  userKey: ["myUserKey"] as const,
};

/** useUpdateProfile changes the display name and the language. */
export function useUpdateProfile() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["MePatch"]) => call("patch", "/me", { body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: authKeys.session });
    },
  });
}

/** useChangePassword changes the password; other sessions end. */
export function useChangePassword() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["PasswordChange"]) => call("post", "/me/password", { body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: accountKeys.sessions });
    },
  });
}

/**
 * userKeyQuery reveals the user key (GET /me/user-key, logged by the
 * server). It is fetched only on request and dropped from memory five
 * minutes after the page no longer uses it.
 */
export function userKeyQuery() {
  return {
    queryKey: accountKeys.userKey,
    queryFn: () => call("get", "/me/user-key"),
    staleTime: Infinity,
    gcTime: 5 * 60_000,
  };
}

/** useRegenerateUserKey makes the first or a new user key. */
export function useRegenerateUserKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call("post", "/me/user-key"),
    onSuccess: (key) => {
      qc.setQueryData(accountKeys.userKey, key);
      void qc.invalidateQueries({ queryKey: authKeys.session });
    },
  });
}

/** useMySessions lists the account's live sessions. */
export function useMySessions() {
  return useQuery({
    queryKey: accountKeys.sessions,
    queryFn: ({ signal }) => call("get", "/me/sessions", { signal }),
  });
}

/** useRevokeSession ends one of the account's sessions. */
export function useRevokeSession() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => call("delete", "/me/sessions/{id}", { path: { id } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: accountKeys.sessions });
    },
  });
}

/** useSignup asks for an account (an activation e-mail follows). */
export function useSignup() {
  return useMutation({
    mutationFn: (body: Schemas["SignupRequest"]) => call("post", "/signup", { body }),
  });
}

/** useActivate uses an activation link with the chosen password; the account is logged in. */
export function useActivate() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["ActivateRequest"]) => call("post", "/signup/activate", { body }),
    onSuccess: async () => {
      qc.removeQueries();
      await qc.invalidateQueries({ queryKey: authKeys.session });
    },
  });
}

/** useForgotPassword asks for a reset e-mail. */
export function useForgotPassword() {
  return useMutation({
    mutationFn: (email: string) => call("post", "/password/forgot", { body: { email } }),
  });
}

/** useResetPassword sets a new password with a reset link. */
export function useResetPassword() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["ResetRequest"]) => call("post", "/password/reset", { body }),
    onSuccess: () => {
      qc.removeQueries();
      qc.setQueryData(authKeys.session, null);
    },
  });
}

/** useAcceptInvite creates the invited account and logs it in. */
export function useAcceptInvite() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas["InviteAccept"]) => call("post", "/invites/accept", { body }),
    onSuccess: async () => {
      qc.removeQueries();
      await qc.invalidateQueries({ queryKey: authKeys.session });
    },
  });
}
