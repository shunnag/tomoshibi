// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "react-router/dom";
import { createBrowserRouter } from "react-router";
import { newQueryClient } from "./api/queryClient";
import { initTheme } from "./app/theme";
import { routes } from "./app/routes";
import { I18nProvider } from "./i18n";
import "./styles/global.css";

initTheme();
const queryClient = newQueryClient();
const router = createBrowserRouter(routes);

const root = document.getElementById("root");
if (root === null) {
  throw new Error("missing #root element");
}

createRoot(root).render(
  <StrictMode>
    <I18nProvider>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nProvider>
  </StrictMode>,
);
