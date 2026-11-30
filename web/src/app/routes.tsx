// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { RouteObject } from "react-router";
import { AppLayout } from "./AppLayout";
import { HomePage } from "./HomePage";
import { NotFoundPage } from "./NotFoundPage";
import { PlaceholderPage } from "./PlaceholderPage";

// Route map of DESIGN 12.1. Every route except "/" renders a placeholder until
// the owning feature package (src/features/<name>) implements it in M3/M4.
// Deferred features (legacy kiosk URL login, adopt list, audit log, uploads)
// have no route here; see docs/ROADMAP.md.
export const plannedRoutes: readonly { path: string; feature: string }[] = [
  { path: "setup", feature: "setup" },
  { path: "login", feature: "auth" },
  { path: "signup", feature: "auth" },
  { path: "signup/sent", feature: "auth" },
  { path: "activate", feature: "auth" },
  { path: "password/*", feature: "auth" },
  { path: "logout", feature: "auth" },
  { path: "profile", feature: "auth" },
  { path: "channels", feature: "channels" },
  { path: "channels/:ch/settings", feature: "channels" },
  { path: "device-keys", feature: "devkeys" },
  { path: "boards", feature: "boards" },
  { path: "boards/:id", feature: "boards" },
  { path: "boards/:id/settings", feature: "boards" },
  { path: "boards/:id/tiles/:chart", feature: "boards" },
  { path: "gallery", feature: "gallery" },
  { path: "monitors/alive", feature: "monitors" },
  { path: "monitors/data", feature: "monitors" },
  { path: "notify", feature: "notify" },
  { path: "admin/users", feature: "admin" },
  { path: "admin/settings", feature: "admin" },
  { path: "admin/import", feature: "admin" },
  { path: "admin/system", feature: "admin" },
  { path: "admin/backups", feature: "admin" },
  { path: "k/:token", feature: "kiosk" },
  { path: "help/*", feature: "help" },
];

export const routes: RouteObject[] = [
  {
    path: "/",
    element: <AppLayout />,
    children: [
      { index: true, element: <HomePage /> },
      ...plannedRoutes.map((r) => ({
        path: r.path,
        element: <PlaceholderPage feature={r.feature} />,
      })),
      { path: "*", element: <NotFoundPage /> },
    ],
  },
];
