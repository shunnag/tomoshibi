// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Feature folder "auth": login, logout, the session and instance hooks.
// Owner rule: one implementer per feature folder at a time. Shared code goes to
// src/app (shell), src/api (generated types, fetch helpers) or src/i18n.
export { LoginPage } from "./LoginPage";
export { LogoutPage } from "./LogoutPage";
export { RequireAuth } from "./RequireAuth";
export { authKeys, safeNext, useLogin, useLogout, useMeta, useSession, useSetup } from "./hooks";
