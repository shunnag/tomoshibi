// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { routes } from "./routes";
import { I18nProvider } from "../i18n";
import { ja } from "../i18n/ja";

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(
    <I18nProvider locale="ja">
      <RouterProvider router={router} />
    </I18nProvider>,
  );
}

describe("routing", () => {
  it("renders the hello page at /", async () => {
    renderAt("/");
    expect(await screen.findByRole("heading", { name: ja.home.title })).toBeTruthy();
  });

  it("renders a placeholder for a planned route", async () => {
    renderAt("/boards/1000000");
    expect(await screen.findByRole("heading", { name: ja.placeholder.title })).toBeTruthy();
  });

  it("renders the not-found page for unknown paths", async () => {
    renderAt("/no/such/page");
    expect(await screen.findByRole("heading", { name: ja.notFound.title })).toBeTruthy();
  });
});
