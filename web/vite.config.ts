// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
/// <reference types="vitest/config" />
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The production bundle is written to web/dist and copied into
// internal/webui/dist by "make web" so that the Go binary can embed it.
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    sourcemap: false,
    // No inline <script>: the CSP is "script-src 'self'" (DESIGN 11.4).
    modulePreload: { polyfill: false },
    // The chart library (tree-shaken ECharts, about 0.5 MB) is its own
    // chunk, loaded only with the board page.
    chunkSizeWarningLimit: 600,
  },
  server: {
    // During "npm run dev" API calls go to a locally running server.
    proxy: {
      "/api": "http://127.0.0.1:18080",
      "/healthz": "http://127.0.0.1:18080",
    },
  },
  test: {
    environment: "happy-dom",
    include: ["src/**/*.test.{ts,tsx}"],
  },
});
