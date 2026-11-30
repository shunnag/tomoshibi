// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router";
import { newQueryClient } from "../api/queryClient";
import { routes } from "./routes";
import { I18nProvider } from "../i18n";
import { ja } from "../i18n/ja";

const meta = {
  name: "Tomoshibi",
  version: "test",
  setupNeeded: false,
  timezone: "Asia/Tokyo",
  limits: { pollMinS: 5, pollMaxS: 300 },
  features: { gallery: false, publicBoards: true, requireLogin: false },
};

function json(status: number, body: unknown, type = "application/json") {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": type } });
}

/** server answers the calls the shell makes for an anonymous visitor. */
function server(setupNeeded = false) {
  return vi.fn((url: string) => {
    if (url === "/api/t1/meta") {
      return Promise.resolve(json(200, { ...meta, setupNeeded }));
    }
    if (url === "/api/t1/session") {
      return Promise.resolve(
        json(
          401,
          { type: "about:blank", title: "Unauthorized", status: 401, code: "unauthenticated" },
          "application/problem+json",
        ),
      );
    }
    return Promise.resolve(
      json(
        404,
        { type: "about:blank", title: "Not Found", status: 404, code: "not_found" },
        "application/problem+json",
      ),
    );
  });
}

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(
    <I18nProvider locale="ja">
      <QueryClientProvider client={newQueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nProvider>,
  );
  return router;
}

describe("routing", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", server());
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("sends anonymous visitors from / to the login page", async () => {
    renderAt("/");
    expect(await screen.findByRole("heading", { name: ja.login.title })).toBeTruthy();
  });

  it("protects the channel list and remembers where to return", async () => {
    const router = renderAt("/channels");
    expect(await screen.findByRole("heading", { name: ja.login.title })).toBeTruthy();
    expect(router.state.location.search).toBe("?next=%2Fchannels");
  });

  it("sends anonymous visitors of a private board to the login page", async () => {
    const router = renderAt("/boards/1000000");
    expect(await screen.findByRole("heading", { name: ja.login.title })).toBeTruthy();
    expect(router.state.location.search).toBe("?next=%2Fboards%2F1000000");
  });

  it("renders a placeholder for a planned route", async () => {
    renderAt("/help/guide");
    expect(await screen.findByRole("heading", { name: ja.placeholder.title })).toBeTruthy();
  });

  it("links the help page to the chart samples", async () => {
    renderAt("/help");
    expect(await screen.findByRole("heading", { name: ja.help.title })).toBeTruthy();
    expect(screen.getByRole("link", { name: ja.help.charts }).getAttribute("href")).toBe(
      "/help/charts",
    );
  });

  it("renders the not-found page for unknown paths", async () => {
    renderAt("/no/such/page");
    expect(await screen.findByRole("heading", { name: ja.notFound.title })).toBeTruthy();
  });

  it("leads every page to the setup while it is needed", async () => {
    vi.stubGlobal("fetch", server(true));
    renderAt("/channels");
    expect(await screen.findByRole("heading", { name: ja.setup.title })).toBeTruthy();
    expect(screen.getByLabelText(ja.setup.code)).toBeTruthy();
  });

  it("offers navigation, theme and language in the header", async () => {
    renderAt("/login");
    expect(await screen.findByRole("navigation", { name: ja.nav.label })).toBeTruthy();
    expect(screen.getByRole("combobox", { name: ja.prefs.theme })).toBeTruthy();
    expect(screen.getByRole("combobox", { name: ja.prefs.language })).toBeTruthy();
  });

  it("folds the navigation into a menu button with a disclosure panel", async () => {
    renderAt("/login");
    const nav = await screen.findByRole("navigation", { name: ja.nav.label });
    const button = screen.getByRole("button", { name: ja.nav.menu });
    const panelId = button.getAttribute("aria-controls") ?? "";
    const panel = document.getElementById(panelId);
    expect(panel?.contains(nav)).toBe(true);
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(panel?.hasAttribute("data-open")).toBe(false);
    fireEvent.click(button);
    expect(button.getAttribute("aria-expanded")).toBe("true");
    expect(panel?.hasAttribute("data-open")).toBe(true);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(button);
    fireEvent.click(button);
    fireEvent.pointerDown(document.body);
    expect(button.getAttribute("aria-expanded")).toBe("false");
  });
});
