// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { lazy, Suspense } from "react";
import type { RouteObject } from "react-router";
import { RequireAuth } from "../features/auth/RequireAuth";
import { LoginPage } from "../features/auth/LoginPage";
import { LogoutPage } from "../features/auth/LogoutPage";
import { ChannelCreatedPage } from "../features/channels/ChannelCreatedPage";
import { ChannelListPage } from "../features/channels/ChannelListPage";
import { SetupPage } from "../features/setup/SetupPage";
// --- m3-admin ---
import {
  ActivatePage,
  ForgotPasswordPage,
  InvitePage,
  ResetPasswordPage,
  SignupPage,
  SignupSentPage,
} from "../features/auth/AccountPages";
import { ProfilePage } from "../features/auth/ProfilePage";
import { RequireAdmin } from "../features/admin/AdminParts";
import { BackupsPage } from "../features/admin/BackupsPage";
import { ImportPage } from "../features/admin/ImportPage";
import { SettingsPage } from "../features/admin/SettingsPage";
import { SystemPage } from "../features/admin/SystemPage";
import { UsersPage } from "../features/admin/UsersPage";
// --- end m3-admin ---
import { AppLayout } from "./AppLayout";
import { HomePage } from "./HomePage";
import { Loading } from "./Loading";
import { NotFoundPage } from "./NotFoundPage";
import { PlaceholderPage } from "./PlaceholderPage";

// Route map of DESIGN 12.1. Routes of the M2 slice render their pages; every
// other planned route renders a placeholder until its feature package
// (src/features/<name>) implements it. Deferred features (legacy kiosk URL
// login, adopt list, audit log, uploads) have no route; see docs/ROADMAP.md.
// The board page carries the chart library; it is loaded on first use so
// that the other pages start quickly.
const BoardPage = lazy(() =>
  import("../features/boards/BoardPage").then((m) => ({ default: m.BoardPage })),
);

export const plannedRoutes: readonly { path: string; feature: string }[] = [
  { path: "channels/:ch/settings", feature: "channels" },
  { path: "device-keys", feature: "devkeys" },
  { path: "boards", feature: "boards" },
  { path: "boards/:id/settings", feature: "boards" },
  { path: "boards/:id/tiles/:chart", feature: "boards" },
  { path: "gallery", feature: "gallery" },
  { path: "monitors/alive", feature: "monitors" },
  { path: "monitors/data", feature: "monitors" },
  { path: "notify", feature: "notify" },
  { path: "k/:token", feature: "kiosk" },
  { path: "help/*", feature: "help" },
];

export const routes: RouteObject[] = [
  {
    path: "/",
    element: <AppLayout />,
    children: [
      { index: true, element: <HomePage /> },
      { path: "setup", element: <SetupPage /> },
      { path: "login", element: <LoginPage /> },
      { path: "logout", element: <LogoutPage /> },
      {
        path: "channels",
        element: (
          <RequireAuth>
            <ChannelListPage />
          </RequireAuth>
        ),
      },
      {
        path: "channels/:ch/created",
        element: (
          <RequireAuth>
            <ChannelCreatedPage />
          </RequireAuth>
        ),
      },
      {
        path: "boards/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <BoardPage />
          </Suspense>
        ),
      },
      // --- m3-admin ---
      { path: "signup", element: <SignupPage /> },
      { path: "signup/sent", element: <SignupSentPage /> },
      { path: "activate", element: <ActivatePage /> },
      { path: "password/forgot", element: <ForgotPasswordPage /> },
      { path: "password/reset", element: <ResetPasswordPage /> },
      { path: "invite", element: <InvitePage /> },
      {
        path: "profile",
        element: (
          <RequireAuth>
            <ProfilePage />
          </RequireAuth>
        ),
      },
      ...(
        [
          ["admin/users", <UsersPage key="users" />],
          ["admin/settings", <SettingsPage key="settings" />],
          ["admin/import", <ImportPage key="import" />],
          ["admin/system", <SystemPage key="system" />],
          ["admin/backups", <BackupsPage key="backups" />],
        ] as const
      ).map(([path, page]) => ({ path, element: <RequireAdmin>{page}</RequireAdmin> })),
      // --- end m3-admin ---
      ...plannedRoutes.map((r) => ({
        path: r.path,
        element: <PlaceholderPage feature={r.feature} />,
      })),
      { path: "*", element: <NotFoundPage /> },
    ],
  },
];
