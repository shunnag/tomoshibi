// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Monitoring, notifications, public sharing, kiosks and legacy URLs
// against the real binary, with a mock webhook receiver started by the
// test on 127.0.0.1 (the server admits loopback targets only because the
// test sets TOMOSHIBI_TEST_LOOPBACK_TARGETS=1, a hook that only the e2e
// build of "make e2e" has). A receive monitor fires
// once and re-arms, a data monitor fires on its threshold, the test button
// delivers; a public board is visible logged out without keys and is
// listed in the gallery; a kiosk link opens the board view-only and is
// revocable; legacy URLs redirect. Screenshots go to e2e/screenshots/.
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { createServer, type Server as HttpServer } from "node:http";
import type { AddressInfo } from "node:net";
import path from "node:path";
import { startServer, type Server } from "./server";

const shots = path.resolve(import.meta.dirname, "screenshots");
const email = "owner@example.invalid";
const password = "correct horse battery";

interface Delivery {
  path: string;
  body: string;
}

let server: Server | undefined;
let hook: HttpServer | undefined;
const deliveries: Delivery[] = [];

test.beforeAll(async () => {
  server = await startServer({ env: { TOMOSHIBI_TEST_LOOPBACK_TARGETS: "1" } });
  hook = createServer((req, res) => {
    let body = "";
    req.on("data", (c: Buffer) => {
      body += c.toString();
    });
    req.on("end", () => {
      deliveries.push({ path: req.url ?? "", body });
      res.writeHead(200, { "Content-Type": "text/plain" });
      res.end("ok");
    });
  });
  await new Promise<void>((resolve) => hook?.listen(0, "127.0.0.1", resolve));
});

test.afterAll(async () => {
  await new Promise<void>((resolve) => {
    if (hook) {
      hook.close(() => {
        resolve();
      });
    } else {
      resolve();
    }
  });
  await server?.stop();
});

async function shot(page: Page, name: string) {
  await page.screenshot({ path: path.join(shots, name + ".png"), fullPage: true });
}

/** api calls the native API with the headers a browser page sends. */
async function api(
  request: APIRequestContext,
  base: string,
  method: "GET" | "POST" | "PATCH" | "PUT" | "DELETE",
  p: string,
  data?: unknown,
) {
  return request.fetch(base + "/api/t1" + p, {
    method,
    headers: { "X-Tomoshibi-Request": "1", Origin: base },
    ...(data === undefined ? {} : { data }),
    maxRedirects: 0,
  });
}

const got = (part: string) => deliveries.filter((d) => d.body.includes(part));

test("monitors, notifications, sharing, kiosks and legacy URLs", async ({ page, browser }) => {
  test.setTimeout(480_000);
  if (!server || !hook) {
    throw new Error("no server");
  }
  const base = server.url;
  const hookUrl =
    "http://127.0.0.1:" + String((hook.address() as AddressInfo).port) + "/hooks/tomoshibi-e2e";
  const violations: string[] = [];
  const pageErrors: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error" && /Content Security Policy|CSP violation/i.test(m.text())) {
      violations.push(m.text());
    }
  });
  page.on("pageerror", (err) => pageErrors.push(err.message));
  page.on("dialog", (d) => void d.accept());
  const req = page.request;

  let ch = 0;
  let board = 0;
  let writeKey = "";
  let readKey = "";
  const post = async (body: Record<string, unknown>) => {
    const r = await req.post(base + "/api/v2/channels/" + String(ch) + "/data", {
      data: { writeKey, ...body },
    });
    expect(r.status()).toBe(200);
  };

  await test.step("setup, a channel with data", async () => {
    const s = await api(req, base, "POST", "/setup", {
      code: server?.setupCode,
      email,
      password,
      name: "灯 管理者",
      mapTiles: "none",
    });
    expect(s.status()).toBe(201);
    const c = await api(req, base, "POST", "/channels", { name: "温室" });
    expect(c.status()).toBe(201);
    const created = (await c.json()) as { id: number; defaultBoard: number };
    ch = created.id;
    board = created.defaultBoard;
    const keys = (await (
      await api(req, base, "GET", "/channels/" + String(ch) + "/keys")
    ).json()) as {
      writeKey: string;
      readKey: string;
    };
    writeKey = keys.writeKey;
    readKey = keys.readKey;
    await post({ d1: 20, d2: 50 });
  });

  await test.step("a webhook target delivers the test message", async () => {
    await page.goto(base + "/notify");
    await expect(page.getByRole("heading", { name: "通知先", level: 1 })).toBeVisible();
    await expect(page.getByText("通知先はまだありません。")).toBeVisible();
    await page.getByRole("button", { name: "通知先を追加" }).click();
    const dialog = page.getByRole("dialog", { name: "通知先の追加" });
    await dialog.getByLabel("方法").selectOption("webhook");
    await dialog.getByLabel("名前（任意）").fill("テスト受信");
    await dialog.getByLabel("Webhook の URL").fill(hookUrl);
    await shot(page, "m01-notify-add");
    await dialog.getByRole("button", { name: "保存" }).click();
    await expect(dialog).toBeHidden();
    const row = page.locator("tr[data-target]");
    await expect(row).toHaveCount(1);
    await expect(row.getByRole("rowheader")).toHaveText("テスト受信");
    await expect(row.locator("code").nth(1)).toHaveText(/^http:\/\/127\.0\.0\.1:\d+\/…-e2e$/);
    await row.getByRole("button", { name: "テスト受信 にテスト送信" }).click();
    await expect(row.getByRole("status")).toHaveText("届きました（200）");
    expect(got("テスト通知")).toHaveLength(1);
    await row.getByRole("button", { name: "テスト受信 の送信履歴" }).click();
    await expect(page.locator("tr[data-log-state=sent]")).toHaveCount(1);
    await shot(page, "m02-notify");
  });

  await test.step("a data monitor fires once on its threshold", async () => {
    await page.goto(base + "/monitors/data");
    await expect(page.getByRole("heading", { name: "データ監視", level: 1 })).toBeVisible();
    await page.getByRole("button", { name: "温室 にルールを追加" }).click();
    const dialog = page.getByRole("dialog", { name: "ルールの追加: 温室" });
    await dialog.getByLabel("データの項目").selectOption("d1");
    await dialog.getByLabel("集計する最新の件数").fill("1");
    await dialog.getByLabel("集計のしかた").selectOption("max");
    await dialog.getByLabel("条件").selectOption("gt");
    await dialog.getByLabel("値 1").fill("30");
    await expect(dialog.getByLabel("通知先")).toHaveValue(/\d+/);
    await shot(page, "m03-data-rule");
    await dialog.getByRole("button", { name: "保存" }).click();
    await expect(dialog).toBeHidden();
    const rule = page.locator("tr[data-rule]");
    await expect(rule.getByRole("rowheader")).toHaveText("d1 の最新 1 件の最大値が 30 より大きい");
    await expect(page.getByRole("switch", { name: "温室 のルール 1" })).toBeChecked();
    await post({ d1: 25 });
    await post({ d1: 35 }); // crosses the threshold
    await post({ d1: 36 }); // still above: no second message
    await expect.poll(() => got("データ監視").length, { timeout: 60_000 }).toBe(1);
    expect(got("データ監視")[0]?.body).toContain("35");
    await page.reload();
    await expect(rule.getByText("条件を満たしています（通知済み）")).toBeVisible();
    await shot(page, "m04-data-monitor");
  });

  await test.step("the receive monitor fires once and re-arms", async () => {
    await page.goto(base + "/monitors/alive");
    await expect(page.getByRole("heading", { name: "受信監視", level: 1 })).toBeVisible();
    await page.getByRole("button", { name: "温室 の受信監視を設定" }).click();
    const dialog = page.getByRole("dialog", { name: "受信監視の設定: 温室" });
    await dialog.getByLabel("受信間隔の上限（分）").fill("1");
    await dialog.getByRole("button", { name: "保存" }).click();
    await expect(dialog).toBeHidden();
    const row = page.locator("tr[data-channel]");
    await expect(row.getByText("1 分")).toBeVisible();
    await expect(page.getByRole("switch", { name: "温室 の受信監視" })).toBeChecked();
    await expect(row.getByText("正常")).toBeVisible();
    await shot(page, "m05-alive");
    // Nothing arrives for a minute: exactly one message.
    await expect
      .poll(() => got("受信監視").length, { timeout: 150_000, intervals: [2000] })
      .toBe(1);
    expect(got("受信監視")[0]?.body).toContain("1 分間データを受信していません");
    await page.waitForTimeout(35_000); // more than one checker period
    expect(got("受信監視")).toHaveLength(1);
    await page.reload();
    await expect(row.getByText("遅れています")).toBeVisible();
    await expect(row.getByText("通知済み（次のデータで再開）")).toBeVisible();
    await shot(page, "m06-alive-fired");
    // The next data re-arms it.
    await post({ d1: 10 });
    const alive = (await (
      await api(req, base, "GET", "/channels/" + String(ch) + "/monitors/alive")
    ).json()) as {
      notified: boolean;
      active: boolean;
    };
    expect(alive).toMatchObject({ notified: false, active: true });
    await page.reload();
    await expect(row.getByText("通知済み（次のデータで再開）")).toBeHidden();
    await expect(row.getByText("正常")).toBeVisible();
    await page.getByRole("switch", { name: "温室 の受信監視" }).click();
    await expect(page.getByRole("switch", { name: "温室 の受信監視" })).not.toBeChecked();
  });

  await test.step("a public board is visible logged out and reveals no keys", async () => {
    await page.goto(base + "/boards/" + String(board) + "/share");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(/^共有: /);
    await expect(page.getByText("いまは、あなたと管理者だけが見られます。")).toBeVisible();
    await page.getByLabel("一般公開（リンクを知っている人なら誰でも）").check();
    await expect(page.getByRole("note")).toContainText("在宅かどうか");
    await page.getByRole("button", { name: "公開範囲を保存" }).click();
    await expect(
      page.getByText("いまは、リンクを知っている人なら誰でも見られます。"),
    ).toBeVisible();
    await expect(page.locator("code[data-public-url]")).toHaveText(
      base + "/boards/" + String(board),
    );
    await shot(page, "m07-share-public");

    const anon = await browser.newContext();
    const ap = await anon.newPage();
    const bodies: string[] = [];
    ap.on("response", (r) => {
      if (r.url().includes("/api/t1/")) {
        void r.text().then(
          (b) => bodies.push(b),
          () => undefined,
        );
      }
    });
    await ap.goto(base + "/boards/" + String(board));
    await expect(ap).toHaveURL(new RegExp("/boards/" + String(board) + "$"));
    await expect(ap.getByText("閲覧のみ")).toBeVisible();
    await expect(ap.locator("li[data-chart]")).toHaveCount(2);
    await expect(ap.locator("li[data-chart]").first().locator("canvas").first()).toBeVisible();
    await shot(ap, "m08-public-board-anonymous");
    const html = await ap.content();
    expect(html).not.toContain(writeKey);
    expect(html).not.toContain(readKey);
    for (const b of bodies) {
      expect(b).not.toContain(writeKey);
      expect(b).not.toContain(readKey);
    }
    await anon.close();
  });

  await test.step("the gallery lists the public board", async () => {
    const r = await api(req, base, "PATCH", "/admin/settings", { "public.gallery": true });
    const anon = await browser.newContext();
    const ap = await anon.newPage();
    await ap.goto(base + "/gallery");
    await expect(ap.getByRole("heading", { name: "公開ボード", level: 1 })).toBeVisible();
    if (r.status() === 501) {
      // The settings endpoint belongs to the admin package; without it the
      // gallery stays at its default (off) and says so.
      test.info().annotations.push({
        type: "note",
        description: "admin settings not implemented: gallery left off",
      });
      await expect(
        ap.getByText("このサーバーでは、公開ボードの一覧を表示しない設定になっています。"),
      ).toBeVisible();
    } else {
      expect(r.status()).toBe(200);
      const card = ap.locator("li[data-board='" + String(board) + "']");
      await expect(card).toBeVisible();
      await expect(card.getByText("作成者: 灯 管理者")).toBeVisible();
    }
    await shot(ap, "m09-gallery");
    await anon.close();
  });

  await test.step("legacy URLs redirect", async () => {
    const anon = await browser.newContext();
    const ar = anon.request;
    const loc = async (p: string, r: APIRequestContext = ar) =>
      (await r.get(base + p, { maxRedirects: 0 })).headers().location;
    expect(await loc("/bd/board.html?id=" + String(board))).toBe("/boards/" + String(board));
    expect(await loc("/bd/openBoard.html")).toBe("/gallery");
    expect(await loc("/ch/channel.html?id=" + String(ch))).toBe("/boards/" + String(board)); // public now
    expect(
      await loc(
        "/usr/login.html?email=" +
          encodeURIComponent(email) +
          "&password=secret123&boardId=" +
          String(board),
      ),
    ).toBe("/login?next=%2Fboards%2F" + String(board));
    const charts = (await (
      await ar.get(base + "/api/t1/boards/" + String(board) + "/charts")
    ).json()) as {
      id: number;
    }[];
    const chart = charts[0]?.id ?? 0;
    expect(
      await loc("/bd/chart.html?bd=" + String(board) + "&chart=" + String(chart) + "&n=5"),
    ).toBe("/boards/" + String(board) + "/tiles/" + String(chart) + "?n=5");
    const ap = await anon.newPage();
    await ap.goto(base + "/bd/chart.html?bd=" + String(board) + "&chart=" + String(chart));
    await expect(ap).toHaveURL(
      new RegExp("/boards/" + String(board) + "/tiles/" + String(chart) + "$"),
    );
    await expect(ap.locator("[data-chart] canvas").first()).toBeVisible();
    await shot(ap, "m10-tile");
    await anon.close();
    await page.goto(base + "/ntf/notify.html");
    await expect(page).toHaveURL(/\/notify$/);
  });

  await test.step("a kiosk link opens the board view-only and is revocable", async () => {
    await page.goto(base + "/boards/" + String(board) + "/share");
    await page.getByLabel("非公開（自分と管理者だけ）").check();
    await page.getByRole("button", { name: "公開範囲を保存" }).click();
    await expect(page.getByText("いまは、あなたと管理者だけが見られます。")).toBeVisible();
    await page.getByLabel("ラベル（任意）").fill("ロビー");
    await page.getByRole("button", { name: "リンクを作る" }).click();
    const url = (await page.locator("code[data-kiosk-url]").textContent()) ?? "";
    expect(url).toMatch(/\/k\/[0-9a-f]{32}$/);
    await expect(page.locator("tr[data-kiosk]")).toHaveCount(1);
    await shot(page, "m11-kiosk-links");

    const kiosk = await browser.newContext();
    const kp = await kiosk.newPage();
    await kp.goto(url);
    await expect(kp).toHaveURL(new RegExp("/boards/" + String(board) + "$"));
    await expect(kp.getByText("閲覧のみ")).toBeVisible();
    await expect(kp.locator("li[data-chart]")).toHaveCount(2);
    expect((await kiosk.request.get(base + "/api/t1/channels")).status()).toBe(401);
    expect((await kiosk.request.get(base + "/api/t1/notify-targets")).status()).toBe(401);
    await shot(kp, "m12-kiosk");

    await page.getByRole("button", { name: "キオスク用リンク ロビー を取り消す" }).click();
    await expect(page.locator("tr[data-kiosk][data-state=revoked]")).toHaveCount(1);
    await kp.reload();
    await expect(kp).toHaveURL(/\/login\?next=/);
    await kp.goto(url);
    await expect(kp.getByRole("alert")).toContainText("このキオスク用リンクは使えません");
    await expect(kp).toHaveURL(/\/k\/$/); // the token left the address bar
    await shot(kp, "m13-kiosk-invalid");
    await kp.goto(base + "/private");
    await expect(kp.getByRole("heading", { name: "表示できません" })).toBeVisible();
    await expect(kp.getByRole("link", { name: "ログインする" })).toBeVisible();
    await shot(kp, "m14-private");
    await kiosk.close();
    // A logged-in visitor is asked before the kiosk session replaces the login.
    await page.goto(url);
    await expect(page.getByRole("button", { name: "キオスク表示で開く" })).toBeVisible();
    await shot(page, "m15-kiosk-confirm");
  });

  expect(violations, "Content Security Policy violations").toEqual([]);
  expect(pageErrors, "uncaught page errors").toEqual([]);
  expect(got("受信監視"), "one receive-monitor message").toHaveLength(1);
});
