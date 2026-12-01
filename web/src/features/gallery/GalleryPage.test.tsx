// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router";
import { newQueryClient } from "../../api/queryClient";
import { routes } from "../../app/routes";
import { I18nProvider } from "../../i18n";
import { ja } from "../../i18n/ja";

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": status < 300 ? "application/json" : "application/problem+json" },
  });
}

function server(gallery: number, body: unknown) {
  return vi.fn((url: string) => {
    if (url === "/api/t1/meta") {
      return Promise.resolve(
        json(200, {
          name: "Tomoshibi",
          version: "test",
          setupNeeded: false,
          features: { gallery: true },
        }),
      );
    }
    if (url.startsWith("/api/t1/gallery")) {
      return Promise.resolve(json(gallery, body));
    }
    return Promise.resolve(json(401, { status: 401, code: "unauthenticated" }));
  });
}

function renderGallery() {
  const router = createMemoryRouter(routes, { initialEntries: ["/gallery"] });
  return render(
    <I18nProvider locale="ja">
      <QueryClientProvider client={newQueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nProvider>,
  );
}

describe("GalleryPage", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("shows public boards as cards with their owner", async () => {
    vi.stubGlobal(
      "fetch",
      server(200, {
        page: 1,
        perPage: 16,
        total: 1,
        boards: [
          { id: 1000000, name: "", excerpt: "東側の温室", ownerName: "灯 管理者", score: 1 },
        ],
      }),
    );
    const view = renderGallery();
    const link = await screen.findByRole("link", { name: "ボード 1000000" });
    expect(link.getAttribute("href")).toBe("/boards/1000000");
    const card = view.container.querySelector("li[data-board='1000000']");
    expect(card?.textContent).toContain("作成者: 灯 管理者");
    expect(card?.textContent).toContain("東側の温室");
    expect(screen.getByText("1 / 1 ページ")).toBeTruthy();
  });

  it("says so when the gallery is turned off", async () => {
    vi.stubGlobal("fetch", server(403, { status: 403, code: "forbidden" }));
    renderGallery();
    expect(await screen.findByText(ja.galleryPage.disabled)).toBeTruthy();
  });
});
