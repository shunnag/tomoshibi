// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// The whole vertical slice against the real binary: first-run setup with
// the code from the server log, logout and login, channel creation with
// masked keys, data from a device (the API a curl command uses), the
// automatic default charts and their live update, the narrow and dark
// layouts, the CSV export and logout. Screenshots of every page go to
// e2e/screenshots/ (git-ignored).
import { expect, test, type Page } from "@playwright/test";
import { readFileSync } from "node:fs";
import path from "node:path";
import { startServer, type Server } from "./server";

const shots = path.resolve(import.meta.dirname, "screenshots");
const email = "owner@example.invalid";
const password = "correct horse battery";
const bom = "\u{feff}";

let server: Server | undefined;

test.beforeAll(async () => {
  server = await startServer();
});

test.afterAll(async () => {
  await server?.stop();
});

async function shot(page: Page, name: string) {
  await page.screenshot({ path: path.join(shots, name + ".png"), fullPage: true });
}

test("vertical slice: setup, login, channel, data, board, CSV, logout", async ({
  page,
  request,
}) => {
  if (!server) {
    throw new Error("no server");
  }
  const srv = server;
  const violations: string[] = [];
  const pageErrors: string[] = [];
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (e) => {
      console.error("CSP violation: " + e.violatedDirective + " " + e.blockedURI);
    });
  });
  page.on("console", (m) => {
    if (m.type() === "error" && /Content Security Policy|CSP violation/i.test(m.text())) {
      violations.push(m.text());
    }
  });
  page.on("pageerror", (err) => pageErrors.push(err.message));
  const base = srv.url;

  await test.step("first-run setup with the code from the server log", async () => {
    await page.goto(base + "/channels");
    await expect(page).toHaveURL(/\/setup$/);
    await expect(page.getByRole("heading", { name: "初期セットアップ" })).toBeVisible();
    await shot(page, "01-setup");
    await page.getByLabel("セットアップコード").fill(srv.setupCode.toLowerCase());
    await page.getByLabel("メールアドレス").fill(email);
    await page.getByLabel("表示名（任意）").fill("灯 管理者");
    await page.getByLabel("パスワード", { exact: true }).fill(password);
    await page.getByLabel("パスワード（確認）").fill(password);
    await page.getByLabel("使わない（インターネットにつながない環境向け）").check();
    await page.getByRole("button", { name: "管理者アカウントを作成" }).click();
    await expect(page).toHaveURL(/\/channels$/);
    await expect(page.getByRole("heading", { name: "マイチャネル" })).toBeVisible();
  });

  await test.step("logout and login", async () => {
    await page.getByText("灯 管理者").click();
    await page.getByRole("button", { name: "ログアウト" }).click();
    await expect(page).toHaveURL(/\/login$/);
    await page.getByLabel("メールアドレス").fill(email);
    await page.getByLabel("パスワード").fill("wrong password");
    await page.getByRole("button", { name: "ログイン" }).click();
    await expect(page.getByRole("alert")).toHaveText(
      "メールアドレスまたはパスワードが正しくありません。",
    );
    await shot(page, "02-login");
    await page.getByLabel("パスワード").fill(password);
    await page.getByRole("button", { name: "ログイン" }).click();
    await expect(page).toHaveURL(/\/channels$/);
    await expect(page.getByText("チャネルはまだありません。", { exact: false })).toBeVisible();
    await shot(page, "03-channels-empty");
  });

  let ch = 0;
  let writeKey = "";
  await test.step("create a channel: id and masked keys with reveal and copy", async () => {
    await page.getByRole("button", { name: "チャネルを作成" }).click();
    await expect(page).toHaveURL(/\/channels\/\d+\/created$/);
    ch = Number(/\/channels\/(\d+)\/created/.exec(page.url())?.[1]);
    expect(ch).toBeGreaterThanOrEqual(1_000_000);
    await expect(page.getByRole("heading", { name: "チャネルを作成しました" })).toBeVisible();
    await expect(page.getByText(String(ch), { exact: true })).toBeVisible();
    const masked = page.locator("code[data-revealed=false]").first();
    await expect(masked).toHaveText(/^\*{12}[0-9a-f]{4}$/);
    await shot(page, "04-channel-created");
    await page.getByRole("button", { name: "ライトキーを表示" }).click();
    const revealed = page.locator("code[data-revealed=true]");
    await expect(revealed).toHaveText(/^[0-9a-f]{16}$/);
    writeKey = (await revealed.textContent()) ?? "";
    await expect(page.locator("pre")).toContainText(writeKey);
    await page.getByRole("button", { name: "リードキーをコピー" }).click();
    await expect(page.getByText("コピーしました")).toBeVisible();
    const copied = await page.evaluate(() => navigator.clipboard.readText());
    expect(copied).toMatch(/^[0-9a-f]{16}$/);
    expect(copied).not.toBe(writeKey);
    await shot(page, "05-channel-created-revealed");
  });

  await test.step("open the default board before any data", async () => {
    await page.getByRole("link", { name: "ボードを開く" }).click();
    await expect(page).toHaveURL(/\/boards\/\d+$/);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      "チャネル " + String(ch) + " のボード",
    );
    await expect(page.getByText("まだグラフがありません。")).toBeVisible();
    await shot(page, "06-board-empty");
  });

  const post = async (body: Record<string, unknown>) => {
    // The request a device or a curl command sends to the device API.
    const r = await request.post(base + "/api/v2/channels/" + String(ch) + "/data", {
      data: { writeKey, ...body },
    });
    expect(r.status()).toBe(200);
    expect(await r.text()).toBe("OK");
  };

  await test.step("the first data from a device creates one line chart per field", async () => {
    await post({ d1: 21.5, d2: 40 });
    const tiles = page.locator("li[data-chart]");
    await expect(tiles).toHaveCount(2, { timeout: 20_000 });
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      "チャネル " + String(ch) + " のボード",
    );
    await expect(page).toHaveTitle("チャネル " + String(ch) + " のボード - Tomoshibi");
    await expect(tiles.nth(0).getByRole("heading")).toHaveText("d1");
    await expect(tiles.nth(1).getByRole("heading")).toHaveText("d2");
    await expect(tiles.nth(0).getByRole("img")).toHaveAttribute("aria-label", /1 件のデータ/);
    await expect(tiles.nth(0).locator("canvas").first()).toBeVisible();
    await expect(tiles.nth(1).locator("canvas").first()).toBeVisible();
    // Side by side on a wide screen (width 4 of 12 columns each).
    const a = await tiles.nth(0).boundingBox();
    const b = await tiles.nth(1).boundingBox();
    expect(a && b && b.x > a.x + a.width - 1 && Math.abs(a.y - b.y) < 2).toBe(true);
  });

  await test.step("the board follows new data by polling", async () => {
    const chart1 = page.locator("li[data-chart]").nth(0).getByRole("img");
    const values: [number, number, Record<string, unknown>][] = [
      [22.25, 41, {}],
      [23, 42, {}],
      [24.5, 44, { cmnt: "door, open" }],
    ];
    for (const [i, [d1, d2, extra]] of values.entries()) {
      await post({ d1, d2, ...extra });
      await expect(chart1).toHaveAttribute(
        "aria-label",
        new RegExp(String(i + 2) + " 件のデータ"),
        {
          timeout: 30_000,
        },
      );
    }
    await expect(chart1).toHaveAttribute("aria-label", /d1 24\.5/);
    await shot(page, "07-board");
  });

  await test.step("narrow screens show one column", async () => {
    await page.setViewportSize({ width: 390, height: 844 });
    const tiles = page.locator("li[data-chart]");
    await expect(async () => {
      const a = await tiles.nth(0).boundingBox();
      const b = await tiles.nth(1).boundingBox();
      expect(a && b && b.y >= a.y + a.height - 1 && Math.abs(a.x - b.x) < 2).toBe(true);
    }).toPass();
    await shot(page, "08-board-narrow");
    await page.setViewportSize({ width: 1280, height: 900 });
  });

  await test.step("dark theme", async () => {
    await page.getByRole("combobox", { name: "表示テーマ" }).selectOption("dark");
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await page.waitForTimeout(300);
    await shot(page, "09-board-dark");
    await page.getByRole("combobox", { name: "表示テーマ" }).selectOption("light");
  });

  await test.step("CSV export of all data in UTC", async () => {
    await page.getByRole("link", { name: "チャネル", exact: true }).click();
    await expect(page.getByRole("heading", { name: "マイチャネル" })).toBeVisible();
    await expect(page.getByRole("row")).toHaveCount(2);
    await shot(page, "10-channels");
    await page.getByRole("button", { name: /のデータを CSV でダウンロード$/ }).click();
    const dialog = page.getByRole("dialog", { name: "CSV ダウンロード" });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByLabel("ローカル時刻（Asia/Tokyo）")).toBeChecked();
    await shot(page, "11-export-dialog");
    await dialog.getByLabel("すべてのデータ").check();
    await dialog.getByLabel("UTC（世界協定時）").check();
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      dialog.getByRole("button", { name: "ダウンロード" }).click(),
    ]);
    expect(download.suggestedFilename()).toBe("data" + String(ch) + ".csv");
    const csv = readFileSync(await download.path(), "utf8");
    expect(csv.startsWith(bom + "created,d1,d2,d3,d4,d5,d6,d7,d8,cmnt\r\n")).toBe(true);
    const lines = csv.slice(1).split("\r\n");
    expect(lines).toHaveLength(6); // header, 4 rows, "" after the last CRLF
    expect(lines[1]).toMatch(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z,21\.5,40,,,,,,,$/);
    expect(lines[4]).toMatch(/,24\.5,44,,,,,,,"door, open"$/);
    await expect(dialog).toBeHidden();
  });

  await test.step("CSV export of recent days in local time", async () => {
    await page.getByRole("button", { name: /のデータを CSV でダウンロード$/ }).click();
    const dialog = page.getByRole("dialog", { name: "CSV ダウンロード" });
    // From yesterday (JST, the instance zone): robust when the run crosses midnight.
    const yesterday = new Date(Date.now() + 9 * 3600_000 - 86_400_000).toISOString().slice(0, 10);
    await dialog.getByLabel("開始日").fill(yesterday);
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      dialog.getByRole("button", { name: "ダウンロード" }).click(),
    ]);
    const csv = readFileSync(await download.path(), "utf8");
    const rows = csv.slice(1).split("\r\n").slice(1, -1);
    expect(rows).toHaveLength(4);
    for (const r of rows) {
      expect(r).toMatch(/^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d{3},/);
    }
  });

  await test.step("logout", async () => {
    await page.getByText("灯 管理者").click();
    await page.getByRole("button", { name: "ログアウト" }).click();
    await expect(page).toHaveURL(/\/login$/);
    await shot(page, "12-logged-out");
    await page.goto(base + "/channels");
    await expect(page).toHaveURL(/\/login\?next=%2Fchannels$/);
  });

  expect(violations, "Content Security Policy violations").toEqual([]);
  expect(pageErrors, "uncaught page errors").toEqual([]);
});
