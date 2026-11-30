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
import { AppLayout } from "./AppLayout";
import { HomePage } from "./HomePage";
import { Loading } from "./Loading";
import { NotFoundPage } from "./NotFoundPage";
// --- m3-monitors ---
import { GalleryPage } from "../features/gallery/GalleryPage";
import { KioskPage } from "../features/kiosk/KioskPage";
import { PrivatePage } from "../features/kiosk/PrivatePage";
import { AliveMonitorsPage } from "../features/monitors/AliveMonitorsPage";
import { DataMonitorsPage } from "../features/monitors/DataMonitorsPage";
import { NotifyPage } from "../features/notify/NotifyPage";
import { SharePage } from "../features/share/SharePage";
// --- end m3-monitors ---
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
// --- m3-monitors ---
const TilePage = lazy(() =>
  import("../features/kiosk/TilePage").then((m) => ({ default: m.TilePage })),
);
// --- end m3-monitors ---

export const plannedRoutes: readonly { path: string; feature: string }[] = [
  { path: "signup", feature: "auth" },
  { path: "signup/sent", feature: "auth" },
  { path: "activate", feature: "auth" },
  { path: "password/*", feature: "auth" },
  { path: "profile", feature: "auth" },
  { path: "channels/:ch/settings", feature: "channels" },
  { path: "device-keys", feature: "devkeys" },
  { path: "boards", feature: "boards" },
  { path: "boards/:id/settings", feature: "boards" },
  { path: "admin/users", feature: "admin" },
  { path: "admin/settings", feature: "admin" },
  { path: "admin/import", feature: "admin" },
  { path: "admin/system", feature: "admin" },
  { path: "admin/backups", feature: "admin" },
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
      // --- m3-monitors ---
      {
        path: "boards/:id/tiles/:chart",
        element: (
          <Suspense fallback={<Loading />}>
            <TilePage />
          </Suspense>
        ),
      },
      {
        path: "boards/:id/share",
        element: (
          <RequireAuth>
            <SharePage />
          </RequireAuth>
        ),
      },
      { path: "gallery", element: <GalleryPage /> },
      {
        path: "monitors/alive",
        element: (
          <RequireAuth>
            <AliveMonitorsPage />
          </RequireAuth>
        ),
      },
      {
        path: "monitors/data",
        element: (
          <RequireAuth>
            <DataMonitorsPage />
          </RequireAuth>
        ),
      },
      {
        path: "notify",
        element: (
          <RequireAuth>
            <NotifyPage />
          </RequireAuth>
        ),
      },
      { path: "k/:token", element: <KioskPage /> },
      { path: "kiosk/:token", element: <KioskPage /> },
      { path: "private", element: <PrivatePage /> },
      // --- end m3-monitors ---
      ...plannedRoutes.map((r) => ({
        path: r.path,
        element: <PlaceholderPage feature={r.feature} />,
      })),
      { path: "*", element: <NotFoundPage /> },
    ],
  },
];
