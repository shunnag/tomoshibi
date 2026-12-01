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

const settingsList = [
  {
    key: "read.max_rows",
    tier: "runtime",
    value: 5000,
    default: 3000,
    kind: "int",
    min: 1,
    pinned: true,
    stored: false,
    strict: 3000,
    source: { kind: "env", name: "TOMOSHIBI_READ_MAX_ROWS" },
  },
  {
    key: "quota.max_ch",
    tier: "runtime",
    value: 100,
    default: 100,
    kind: "int",
    min: 0,
    pinned: false,
    stored: false,
    strict: 8,
    source: { kind: "default" },
  },
  {
    key: "notify.allow_private",
    tier: "runtime",
    value: false,
    default: false,
    kind: "bool",
    pinned: false,
    stored: false,
    strict: null,
    source: { kind: "default" },
  },
  {
    key: "http.read_timeout_s",
    tier: "bootstrap",
    value: 60,
    default: 60,
    kind: "int",
    pinned: true,
    stored: true,
    strict: null,
    source: { kind: "file", name: "/data/tomoshibi.toml", line: 3 },
  },
];

function server(role: string) {
  return vi.fn((url: string) => {
    if (url === "/api/t1/meta") {
      return Promise.resolve(json(200, meta));
    }
    if (url === "/api/t1/session") {
      return Promise.resolve(json(200, user(role)));
    }
    if (url === "/api/t1/admin/settings") {
      return Promise.resolve(json(200, settingsList));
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

  it("shows pinned settings read-only with their source", async () => {
    vi.stubGlobal("fetch", server("admin"));
    renderAt("/admin/settings");
    const note = await screen.findByTestId("pinned-read.max_rows");
    expect(note.textContent).toContain("環境変数 TOMOSHIBI_READ_MAX_ROWS");
    const pinned = document.getElementById("setting-read-max_rows") as HTMLInputElement;
    const editable = document.getElementById("setting-quota-max_ch") as HTMLInputElement;
    expect(pinned.disabled).toBe(true);
    expect(pinned.value).toBe("5000");
    expect(editable.disabled).toBe(false);
    expect(screen.queryByTestId("pinned-quota.max_ch")).toBeNull();
    expect(screen.getByText("設定元: 設定ファイル /data/tomoshibi.toml の 3 行目")).toBeTruthy();
    // The private-target switch explains what it opens.
    const toggle = document.getElementById("setting-notify-allow_private") as HTMLInputElement;
    expect(toggle.type).toBe("checkbox");
    expect(toggle.checked).toBe(false);
    expect(screen.getByText(/Node-RED/).textContent).toContain("メタデータ");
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
