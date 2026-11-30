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
import { formatBytes } from "./hooks";
import { browserName } from "../auth/ProfilePage";

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const meta = {
  name: "Tomoshibi",
  version: "test",
  setupNeeded: false,
  signup: "closed",
  smtp: false,
};

function user(role: string) {
  return {
    kind: "full",
    expires: "2026-12-30T00:00:00.000Z",
    user: {
      id: 1000000,
      email: "a@example.invalid",
      name: "A",
      role,
      locale: "ja",
      hasUserKey: false,
    },
  };
}

function server(role: string) {
  return vi.fn((url: string) => {
    if (url === "/api/t1/meta") {
      return Promise.resolve(json(200, meta));
    }
    if (url === "/api/t1/session") {
      return Promise.resolve(json(200, user(role)));
    }
    if (url.startsWith("/api/t1/admin/users")) {
      return Promise.resolve(
        json(200, {
          page: 1,
          perPage: 50,
          total: 1,
          users: [
            {
              id: 1000000,
              email: "a@example.invalid",
              name: "A",
              role: "admin",
              state: "active",
              channels: 2,
              hasUserKey: false,
              hasPassword: true,
              created: "2026-11-30T00:00:00.000Z",
              lastLogin: null,
            },
          ],
        }),
      );
    }
    return Promise.resolve(
      json(404, { type: "about:blank", title: "Not Found", status: 404, code: "not_found" }),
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
}

describe("admin pages", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("lists users for administrators, with the admin menu entry", async () => {
    vi.stubGlobal("fetch", server("admin"));
    renderAt("/admin/users");
    expect(await screen.findByRole("heading", { name: ja.admin.usersTitle })).toBeTruthy();
    expect(await screen.findByText("a@example.invalid")).toBeTruthy();
    expect(screen.getByRole("link", { name: ja.admin.nav })).toBeTruthy();
  });

  it("refuses members and hides the admin menu entry", async () => {
    vi.stubGlobal("fetch", server("member"));
    renderAt("/admin/settings");
    expect(await screen.findByText(ja.admin.forbidden)).toBeTruthy();
    expect(screen.queryByRole("link", { name: ja.admin.nav })).toBeNull();
  });

  it("explains a closed sign-up", async () => {
    vi.stubGlobal("fetch", server("member"));
    renderAt("/signup");
    expect(await screen.findByText(ja.account.signupClosed)).toBeTruthy();
  });
});

describe("formatting", () => {
  it("formats byte counts", () => {
    expect(formatBytes(512, "en")).toBe("512 B");
    expect(formatBytes(1536, "en")).toBe("1.5 KiB");
    expect(formatBytes(300 * 1024 * 1024, "en")).toBe("300 MiB");
  });

  it("names browsers", () => {
    expect(
      browserName(
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36",
        "?",
      ),
    ).toBe("Chrome / macOS");
    expect(browserName("curl/8.0", "?")).toBe("curl");
    expect(browserName("", "?")).toBe("?");
  });
});
