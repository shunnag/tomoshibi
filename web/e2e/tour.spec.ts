// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// A tour of every page of the product against the real binary, with
// realistic synthetic data: a greenhouse channel with a day of readings,
// a channel of daily temperature spreads, a moving sensor with positions,
// a board with all twelve chart types plus the number, location and photo
// tiles, monitors, a notification target, sharing, a kiosk link, the
// gallery, the account and administration pages and the help. Each page
// is shot into e2e/screenshots/tour/ in the light theme at 1280 x 900,
// and the board also in the dark theme and 390 px wide, with the header's
// menu open. A curated set is copied into docs/images ("make docs-images"). Visible texts are
// checked for message keys and placeholders that were not filled in;
// ASCII words are listed in tour/texts.json for review.
import {
  expect,
  request as pwRequest,
  test,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import { mkdirSync, writeFileSync } from "node:fs";
import path from "node:path";
import { startServer, type Server } from "./server";

const shots = path.resolve(import.meta.dirname, "screenshots", "tour");
const admin = {
  email: "akari@example.invalid",
  password: "correct horse battery",
  name: "灯 管理者",
};
const member = {
  email: "hanako@example.invalid",
  password: "hanako password 1",
  name: "佐藤 花子",
};
const write = { "X-Tomoshibi-Request": "1" };

let server: Server | undefined;

// Native controls (date inputs, file pickers) are drawn by the headless
// browser in its own language (English), whatever the page's language.
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 });

test.beforeAll(async () => {
  mkdirSync(shots, { recursive: true });
  server = await startServer();
});

test.afterAll(async () => {
  await server?.stop();
});

/** rng is a small deterministic generator, so that every run draws the same data. */
function rng(seed: number) {
  let s = seed >>> 0;
  return () => {
    s = (s * 1664525 + 1013904223) >>> 0;
    return s / 2 ** 32;
  };
}

const round = (v: number, digits = 1) => Math.round(v * 10 ** digits) / 10 ** digits;

/** greenhouse is a day of readings every 10 minutes, oldest first. */
function greenhouse(now: number) {
  const r = rng(7);
  const rows: Record<string, unknown>[] = [];
  const step = 10 * 60_000;
  for (let i = 143; i >= 0; i--) {
    const ts = now - i * step;
    const hour = new Date(ts + 9 * 3_600_000).getUTCHours() + new Date(ts).getUTCMinutes() / 60;
    const sun = Math.sin(((hour - 9) / 24) * 2 * Math.PI);
    const temp = 22 + 5 * sun + (r() - 0.5) * 0.6;
    const day = hour >= 6 && hour < 18;
    const shower = hour >= 14 && hour < 16;
    const row: Record<string, unknown> = {
      created: new Date(ts).toISOString(),
      d1: round(temp),
      d2: round(65 - 12 * sun + (r() - 0.5) * 2),
      d3: shower ? round(0.4 + r() * 2.1) : 0,
      d4: day ? 0 : round(0.35 + r() * 0.1, 2),
      d5: temp > 24 ? round(0.15 + (temp - 24) * 0.08, 2) : 0.02,
      d6: i % 18 < 2 ? 1 : 0,
      d7: temp < 19 ? 1 : 0,
      // States from the second row of the state colour table: green normal,
      // cyan watering, orange ventilating, blue heating.
      d8: i % 18 < 2 ? 13 : temp > 25 ? 10 : temp < 19 ? 14 : 12,
    };
    if (i === 100) {
      row.cmnt = "換気扇を点検";
    }
    if (i === 30) {
      row.cmnt = "苗を植え替え";
    }
    rows.push(row);
  }
  return rows;
}

/** spreads are a month of daily temperature spreads (minimum, quartiles, maximum). */
function spreads(now: number) {
  const r = rng(11);
  const rows: Record<string, unknown>[] = [];
  const midnight = Math.floor((now + 9 * 3_600_000) / 86_400_000) * 86_400_000 - 9 * 3_600_000;
  for (let i = 29; i >= 0; i--) {
    const mid = 12 + 6 * Math.sin((i / 29) * Math.PI) + (r() - 0.5) * 2;
    const spread = 4 + r() * 4;
    rows.push({
      created: new Date(midnight - i * 86_400_000 + 12 * 3_600_000).toISOString(),
      d1: round(mid - spread),
      d2: round(mid - spread / 3),
      d3: round(mid),
      d4: round(mid + spread / 3),
      d5: round(mid + spread),
    });
  }
  return rows;
}

/** route is an hour of a moving sensor with its position, every minute. */
function route(now: number) {
  const r = rng(5);
  const rows: Record<string, unknown>[] = [];
  for (let i = 59; i >= 0; i--) {
    const k = (59 - i) / 59;
    rows.push({
      created: new Date(now - i * 60_000).toISOString(),
      lat: round(34.97 + 0.03 * Math.sin(k * Math.PI) + (r() - 0.5) * 0.002, 5),
      lng: round(138.36 + 0.06 * k + (r() - 0.5) * 0.002, 5),
      d1: round(8 + 22 * Math.sin(k * Math.PI * 1.5) ** 2 + r() * 3),
    });
  }
  return rows;
}

/** photoSvg stands in for the photo a channel links to. */
const photoSvg = [
  '<svg xmlns="http://www.w3.org/2000/svg" width="640" height="420" viewBox="0 0 640 420">',
  '<rect width="640" height="420" fill="#cfe8f7"/>',
  '<rect y="300" width="640" height="120" fill="#7fb069"/>',
  '<path d="M90 300 V170 L320 70 L550 170 V300 Z" fill="#e8f4ea" stroke="#5b7f66" stroke-width="6"/>',
  '<path d="M320 70 V300 M205 120 V300 M435 120 V300 M90 230 H550" stroke="#5b7f66" stroke-width="4"/>',
  '<g fill="#3d8b40"><circle cx="150" cy="285" r="16"/><circle cx="260" cy="285" r="18"/>',
  '<circle cx="380" cy="285" r="15"/><circle cx="490" cy="285" r="17"/></g>',
  '<circle cx="560" cy="70" r="34" fill="#f6c945"/>',
  "</svg>",
].join("");

interface Texts {
  page: string;
  keys: string[];
  ascii: string[];
}
const texts: Texts[] = [];

/** Words of the product or of the data that stay in ASCII in the Japanese UI. */
const asciiAllowed = new Set(
  (
    "Tomoshibi CSV API URL https http Webhook Slack LINE Messaging Discord Teams ntfy SMTP STARTTLS TLS " +
    "OpenStreetMap Leaflet JSON IANA UTC Asia Tokyo ID IDs PM2.5 PM kWh mm example invalid org com " +
    "hooks slack services d1 d2 d3 d4 d5 d6 d7 d8 akari hanako akari@example.invalid hanako@example.invalid " +
    "png jpg svg tar gz none osm Google Drive Dropbox Flickr Ambient GitHub HTTP HTTPS"
  ).split(" "),
);

/** shot saves a full-page screenshot and checks the visible texts of the page. */
async function shot(page: Page, name: string, fullPage = true) {
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: path.join(shots, name + ".png"), fullPage });
  const body = await page.locator("body").innerText();
  const keys = [
    ...body.matchAll(
      /\b(?:chartType|chartOpt|charts|boardPage|chartDialog|admin|account)\.[\w.]+/g,
    ),
    // Placeholders left in a message ({name}); map tile URL templates ({z}/{x}/{y}) are values.
    ...[...body.matchAll(/\{[a-zA-Z]+\}/g)].filter((m) => !/^\{[sxyz]\}$/.test(m[0])),
    ...body.matchAll(/\bundefined\b|\bNaN\b|\[object Object\]/g),
  ].map((m) => m[0]);
  const ascii = [...new Set(body.match(/[A-Za-z][A-Za-z0-9.@_-]{2,}/g) ?? [])].filter(
    (w) => !asciiAllowed.has(w) && !/^[0-9a-f-]{8,}$/i.test(w),
  );
  texts.push({ page: name, keys, ascii });
  expect(keys, "message keys or placeholders on " + name).toEqual([]);
}

/** watch collects CSP violations and uncaught errors of a page. */
async function watch(page: Page) {
  const problems: string[] = [];
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (e) => {
      console.error("CSP violation: " + e.violatedDirective + " " + e.blockedURI);
    });
  });
  page.on("console", (m) => {
    if (m.type() === "error" && /Content Security Policy|CSP violation/i.test(m.text())) {
      problems.push(m.text());
    }
  });
  page.on("pageerror", (err) => problems.push(err.message));
  await page.route("https://photos.example.invalid/**", (r) =>
    r.fulfill({ status: 200, contentType: "image/svg+xml", body: photoSvg }),
  );
  return problems;
}

async function ok<T>(r: Awaited<ReturnType<APIRequestContext["get"]>>): Promise<T> {
  expect(r.ok(), r.url() + " " + String(r.status()) + " " + (await r.text())).toBe(true);
  return (await r.json()) as T;
}

/** tilesDrawn waits until every tile of the board in view has drawn its data. */
async function tilesDrawn(page: Page, count: number) {
  const tiles = page.locator("[data-chart]");
  await expect(tiles).toHaveCount(count);
  await expect(page.getByText("グラフを読み込み中…")).toHaveCount(0);
  for (const kind of ["canvas"]) {
    const n = await page.locator(kind).count();
    expect(n).toBeGreaterThan(0);
  }
  await expect
    .poll(async () =>
      page.evaluate(() =>
        [...document.querySelectorAll("canvas")].every(
          (c) => c.closest("[data-rendered-at]") !== null,
        ),
      ),
    )
    .toBe(true);
  await expect(page.locator(".tm-dot").first()).toBeVisible();
  for (const img of await page.locator("img[src^='https://photos']").all()) {
    await expect
      .poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth))
      .toBeGreaterThan(0);
  }
  await page.waitForTimeout(400);
}

test("tour: every page with synthetic data", async ({ page, browser }) => {
  test.setTimeout(600_000);
  if (!server) {
    throw new Error("no server");
  }
  const base = server.url;
  const problems = await watch(page);
  await page.emulateMedia({ colorScheme: "light" });
  await page.setViewportSize({ width: 1280, height: 900 });
  const api = page.request;
  const now = Math.floor(Date.now() / 600_000) * 600_000;

  // --- before and around the login ---
  await page.goto(base + "/setup");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await shot(page, "01-setup");
  expect(
    (
      await api.post(base + "/api/t1/setup", {
        headers: write,
        data: { code: server.setupCode, ...admin, timezone: "Asia/Tokyo", mapTiles: "none" },
      })
    ).status(),
  ).toBe(201);
  await api.delete(base + "/api/t1/session", { headers: write });
  await page.goto(base + "/login");
  await expect(page.getByRole("heading", { name: "ログイン" })).toBeVisible();
  await shot(page, "02-login");
  for (const [p, name] of [
    ["/signup", "03-signup"],
    ["/signup/sent", "04-signup-sent"],
    ["/password/forgot", "05-password-forgot"],
    ["/activate?t=" + "0".repeat(64), "06-activate-invalid"],
    ["/no/such/page", "07-not-found"],
  ] as const) {
    await page.goto(base + p);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.waitForTimeout(300);
    await shot(page, name);
  }
  await ok(
    await api.post(base + "/api/t1/session", {
      headers: write,
      data: { email: admin.email, password: admin.password },
    }),
  );

  // --- synthetic data through the API ---
  const fieldsA = [
    ["気温", "1"],
    ["湿度", "2"],
    ["降水量", "3"],
    ["照明の電力", "4"],
    ["換気扇の電力", "5"],
    ["ポンプ", "6"],
    ["ヒーター", "7"],
    ["状態", "8"],
  ].map(([name, color]) => ({ name, color }));
  const chA = await ok<{ id: number; defaultBoard: number }>(
    await api.post(base + "/api/t1/channels", {
      headers: write,
      data: {
        name: "温室 1 号",
        description: "南側の温室。苗の育成用。",
        fields: fieldsA,
        location: [138.383, 34.976],
        photo: "https://photos.example.invalid/greenhouse.svg",
        thresholds: { d6: 0.5, d7: 0.5 },
      },
    }),
  );
  const empty = Array.from({ length: 8 }, (_, i) => ({ name: "", color: String(i + 1) }));
  const chB = await ok<{ id: number }>(
    await api.post(base + "/api/t1/channels", {
      headers: write,
      data: {
        name: "外気温（日ごと）",
        fields: ["最低", "第 1 四分位", "中央値", "第 3 四分位", "最高", "", "", ""].map(
          (name, i) => ({ name, color: String(i + 1) }),
        ),
      },
    }),
  );
  const chC = await ok<{ id: number }>(
    await api.post(base + "/api/t1/channels", {
      headers: write,
      data: {
        name: "移動観測車",
        fields: [{ name: "PM2.5", color: "9" }, ...empty.slice(1)],
      },
    }),
  );
  const post = async (ch: number, data: Record<string, unknown>[]) => {
    const keys = await ok<{ writeKey: string }>(
      await api.get(base + "/api/t1/channels/" + String(ch) + "/keys"),
    );
    const r = await api.post(base + "/api/v2/channels/" + String(ch) + "/dataarray", {
      data: { writeKey: keys.writeKey, data },
    });
    expect(r.status(), await r.text()).toBe(200);
  };
  await post(chA.id, greenhouse(now));
  await post(chB.id, spreads(now));
  await post(chC.id, route(now));

  // Twelve chart types and three more tiles: above the default of 12 tiles
  // per board, so the administrator raises the quota first.
  await ok(
    await api.patch(base + "/api/t1/admin/settings", {
      headers: write,
      data: { "quota.max_charts": 16 },
    }),
  );
  const board = await ok<{ id: number }>(
    await api.post(base + "/api/t1/boards", {
      headers: write,
      data: {
        name: "温室の様子",
        description: "温室 1 号の一日と、外気温・移動観測のまとめ。",
        chartHeight: 3,
      },
    }),
  );
  const tiles: Record<string, unknown>[] = [
    {
      type: "line",
      name: "気温と湿度",
      left: 0,
      top: 0,
      width: 6,
      options: { d1: "0", d2: "1", n: 144 },
    },
    {
      type: "smooth",
      name: "気温（1 時間平均）",
      left: 6,
      top: 0,
      width: 6,
      options: { d1: "0", n: 144, calc: "average", calcrange: "60" },
    },
    { type: "column", name: "降水量", left: 0, top: 3, width: 4, options: { d3: "0", n: 144 } },
    {
      type: "stackedcolumn",
      name: "電力",
      left: 4,
      top: 3,
      width: 4,
      options: { d4: "0", d5: "0", n: 144 },
    },
    {
      type: "scatter",
      name: "気温と湿度の関係",
      left: 8,
      top: 3,
      width: 4,
      options: { d1: "0", d2: "1", n: 144 },
    },
    {
      type: "map",
      name: "移動観測（PM2.5）",
      left: 0,
      top: 6,
      width: 6,
      channel: chC.id,
      options: { d1: "0", n: 60 },
    },
    {
      type: "timeline",
      name: "ポンプとヒーター",
      left: 6,
      top: 6,
      width: 6,
      options: { d6: "0", d7: "0", n: 144 },
    },
    {
      type: "gauge",
      name: "いまの気温",
      left: 0,
      top: 9,
      width: 4,
      options: {
        d1: "0",
        v0Min: 0,
        v0Max: 40,
        GMin: 0,
        GMax: 65,
        YMin: 65,
        YMax: 80,
        RMin: 80,
        RMax: 100,
      },
    },
    {
      type: "bar",
      name: "いまの値",
      left: 4,
      top: 9,
      width: 4,
      options: { d1: "0", d2: "0", v0Min: 0, v0Max: 100 },
    },
    {
      type: "number",
      name: "気温・湿度",
      left: 8,
      top: 9,
      width: 4,
      options: { d1: "0", d2: "0" },
    },
    {
      type: "list",
      name: "記録",
      left: 0,
      top: 12,
      width: 6,
      options: { d1: "0", d2: "0", d3: "0", n: 50 },
    },
    { type: "state", name: "運転状態", left: 6, top: 12, width: 6, options: { d8: "0", n: 144 } },
    {
      type: "boxplot",
      name: "外気温の分布",
      left: 0,
      top: 15,
      width: 6,
      channel: chB.id,
      options: { n: 30 },
    },
    { infotype: "loc", name: "設置場所", left: 6, top: 15, width: 3, options: {} },
    { infotype: "photo", name: "温室の写真", left: 9, top: 15, width: 3, options: {} },
  ];
  const chartIds: number[] = [];
  for (const tile of tiles) {
    const created = await ok<{ id: number }>(
      await api.post(base + "/api/t1/boards/" + String(board.id) + "/charts", {
        headers: write,
        data: { channel: chA.id, infotype: "data", ...tile },
      }),
    );
    chartIds.push(created.id);
  }

  // Monitors, a notification target, a backup, the gallery and a member.
  const target = await ok<{ id: number }>(
    await api.post(base + "/api/t1/notify-targets", {
      headers: write,
      data: {
        name: "温室の通知（Webhook）",
        service: "webhook",
        preset: "generic",
        param: "https://hooks.example.invalid/tomoshibi/greenhouse",
      },
    }),
  );
  await ok(
    await api.put(base + "/api/t1/channels/" + String(chA.id) + "/monitors/alive", {
      headers: write,
      data: { minutes: 30, notify: target.id, active: true },
    }),
  );
  await ok(
    await api.post(base + "/api/t1/channels/" + String(chA.id) + "/monitors/data", {
      headers: write,
      data: {
        field: "d1",
        num: 3,
        calc: "avg",
        eval: "gt",
        val1: 30,
        notify: target.id,
        active: true,
      },
    }),
  );
  await ok(
    await api.post(base + "/api/t1/channels/" + String(chA.id) + "/monitors/data", {
      headers: write,
      data: {
        field: "d2",
        num: 1,
        calc: "min",
        eval: "lt",
        val1: 40,
        notify: target.id,
        active: false,
      },
    }),
  );
  await ok(
    await api.patch(base + "/api/t1/admin/settings", {
      headers: write,
      data: { "public.gallery": true },
    }),
  );
  await ok(
    await api.put(base + "/api/t1/boards/" + String(board.id) + "/share", {
      headers: write,
      data: { visibility: "public" },
    }),
  );
  const kiosk = await ok<{ url: string }>(
    await api.post(base + "/api/t1/boards/" + String(board.id) + "/kiosk-links", {
      headers: write,
      data: { label: "事務所のディスプレイ" },
    }),
  );
  await ok(await api.post(base + "/api/t1/admin/backups", { headers: write }));
  const hanako = await ok<{ id: number }>(
    await api.post(base + "/api/t1/admin/users", {
      headers: write,
      data: { ...member, role: "member" },
    }),
  );
  await ok(
    await api.post(base + "/api/t1/admin/invites", {
      headers: write,
      data: { email: "guest@example.invalid", role: "viewer" },
    }),
  );
  // The member's own channel and default board, for the administrator's view of it.
  const other = await pwRequest.newContext();
  await ok(
    await other.post(base + "/api/t1/session", {
      headers: write,
      data: { email: member.email, password: member.password },
    }),
  );
  const chH = await ok<{ id: number; defaultBoard: number }>(
    await other.post(base + "/api/t1/channels", {
      headers: write,
      data: { name: "花子の温度計" },
    }),
  );
  const keysH = await ok<{ writeKey: string }>(
    await other.get(base + "/api/t1/channels/" + String(chH.id) + "/keys"),
  );
  expect(
    (
      await other.post(base + "/api/v2/channels/" + String(chH.id) + "/dataarray", {
        data: {
          writeKey: keysH.writeKey,
          data: greenhouse(now)
            .slice(-30)
            .map((r) => ({ created: r.created, d1: r.d1 })),
        },
      })
    ).status(),
  ).toBe(200);
  await other.dispose();

  // --- channels ---
  await page.goto(base + "/channels");
  await expect(page.getByRole("cell", { name: /温室 1 号/ }).first()).toBeVisible();
  await shot(page, "10-channels");
  await page.goto(base + "/channels/" + String(chA.id) + "/created");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await shot(page, "11-channel-created");
  await page.goto(base + "/channels/" + String(chA.id) + "/settings");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.locator(".leaflet-container").first()).toBeVisible();
  await page.waitForTimeout(500);
  await shot(page, "12-channel-settings");
  await page.goto(base + "/channels");
  await page
    .getByRole("button", { name: /温室 1 号.*CSV|CSV/ })
    .first()
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await shot(page, "13-export-dialog", false);
  await page.getByRole("dialog").getByRole("button", { name: "キャンセル" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.getByRole("button", { name: "温室 1 号 に CSV を取り込む" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await shot(page, "14-import-dialog", false);
  await page.goto(base + "/device-keys");
  await expect(page.getByRole("heading", { name: "デバイスキー", level: 1 })).toBeVisible();
  await shot(page, "15-device-keys");

  // --- boards ---
  await page.goto(base + "/boards");
  await expect(page.getByRole("link", { name: "温室の様子" }).first()).toBeVisible();
  await shot(page, "20-boards");
  const boardUrl = base + "/boards/" + String(board.id);
  await page.goto(boardUrl);
  await tilesDrawn(page, tiles.length);
  await shot(page, "21-board");
  await page.getByRole("button", { name: "編集", exact: true }).click();
  await expect(page.getByRole("button", { name: "グラフを追加" })).toBeVisible();
  await page.waitForTimeout(300);
  await shot(page, "22-board-edit");
  await page.getByRole("button", { name: "グラフを追加" }).click();
  await page.getByRole("button", { name: "「新しいグラフ」の設定" }).click();
  const wizard = page.getByRole("dialog", { name: "グラフを追加" });
  await expect(wizard).toBeVisible();
  await expect(wizard.getByLabel("チャネル", { exact: true })).toHaveValue(String(chA.id));
  await shot(page, "23-chart-wizard-step1", false);
  await wizard.getByRole("radio", { name: "散布図", exact: true }).check();
  await wizard.getByRole("button", { name: "次へ" }).click();
  await expect(wizard.getByLabel("グラフの名前")).toBeVisible();
  await shot(page, "24-chart-wizard-step2", false);
  await wizard.getByRole("button", { name: "キャンセル" }).click();
  // The settings of a tile group the options: count and date, aggregation,
  // the axes, the appearance.
  await page.getByRole("button", { name: "「気温と湿度」の設定" }).click();
  const settings = page.getByRole("dialog", { name: "グラフの設定" });
  await expect(settings.getByRole("group", { name: "左軸", exact: true })).toBeVisible();
  expect(await settings.locator("fieldset[data-group] > legend").allInnerTexts()).toEqual([
    "表示する件数と日付",
    "データの集計",
    "左軸",
    "右軸",
    "見た目",
  ]);
  await expect(
    settings.getByRole("group", { name: "右軸", exact: true }).getByLabel("対数目盛にする"),
  ).not.toBeChecked();
  await settings.locator('fieldset[data-group="layer"]').scrollIntoViewIfNeeded();
  await shot(page, "24-chart-settings", false);
  await settings.getByRole("button", { name: "キャンセル" }).click();
  await expect(settings).toHaveCount(0);
  // The settings page opened while the board was private does not undo a
  // publication made on the share page meanwhile when it saves.
  const sharePath = base + "/api/t1/boards/" + String(board.id) + "/share";
  await ok(await api.put(sharePath, { headers: write, data: { visibility: "private" } }));
  await page.goto(boardUrl + "/settings");
  await expect(page.getByRole("heading", { name: "ボードの設定" })).toBeVisible();
  const published = await ok<{ viewToken: string | null }>(
    await api.put(sharePath, { headers: write, data: { visibility: "public" } }),
  );
  expect(published.viewToken).toMatch(/^[0-9a-f]{16}$/);
  await page
    .getByLabel("説明", { exact: true })
    .fill("温室 1 号の一日と、外気温・移動観測のまとめ。");
  await page.getByRole("button", { name: "保存", exact: true }).click();
  await expect(page.getByText("保存しました。")).toBeVisible();
  const after = await ok<{ visibility: string; viewToken: string | null }>(
    await api.get(sharePath),
  );
  expect(after).toMatchObject({ visibility: "public", viewToken: published.viewToken });
  await page.reload();
  await expect(page.getByRole("heading", { name: "ボードの設定" })).toBeVisible();
  await shot(page, "25-board-settings");
  await page.goto(boardUrl + "/share");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.getByText("事務所のディスプレイ")).toBeVisible();
  await shot(page, "26-share");
  await page.goto(boardUrl + "/tiles/" + String(chartIds[0]));
  await expect(page.locator("[data-rendered-at]").first()).toBeAttached();
  await page.waitForTimeout(300);
  await shot(page, "27-tile");

  // The administrator on the member's board: the wizard offers the owner's channels.
  await page.goto(base + "/boards/" + String(chH.defaultBoard) + "?edit");
  await expect(page.getByRole("button", { name: "グラフを追加" })).toBeVisible();
  await page.getByRole("button", { name: "グラフを追加" }).click();
  await page.getByRole("button", { name: "「新しいグラフ」の設定" }).click();
  await expect(page.getByTestId("foreign-owner")).toContainText(member.name);
  await expect(page.getByRole("dialog").getByLabel("チャネル", { exact: true })).toHaveValue(
    String(chH.id),
  );
  await shot(page, "28-admin-on-member-board-wizard", false);
  await page.keyboard.press("Escape");

  // --- dark theme and a narrow screen ---
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto(boardUrl);
  await tilesDrawn(page, tiles.length);
  await shot(page, "29-board-dark");
  await page.emulateMedia({ colorScheme: "light" });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(boardUrl);
  await tilesDrawn(page, tiles.length);
  await shot(page, "30-board-390");
  // On a narrow screen the header is one row; the navigation and the
  // preferences open below it from the menu button.
  const menu = page.getByRole("button", { name: "メニュー", exact: true });
  const mainNav = page.getByRole("navigation", { name: "メインメニュー" });
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await expect(mainNav).toBeHidden();
  expect((await page.getByRole("banner").boundingBox())?.height).toBeLessThan(64);
  await menu.click();
  await expect(menu).toHaveAttribute("aria-expanded", "true");
  await expect(mainNav.getByRole("link", { name: "チャネル" })).toBeVisible();
  await expect(page.getByRole("combobox", { name: "表示テーマ" })).toBeVisible();
  await shot(page, "31-menu-390", false);
  await page.keyboard.press("Escape");
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await expect(menu).toBeFocused();
  await menu.click();
  await mainNav.getByRole("link", { name: "ボード", exact: true }).click();
  await expect(page).toHaveURL(/\/boards$/);
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(menu).toBeHidden();
  await expect(mainNav.getByRole("link", { name: "チャネル" })).toBeVisible();

  // --- monitors and notifications ---
  await page.goto(base + "/monitors/alive");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.getByText("温室 1 号").first()).toBeVisible();
  await shot(page, "40-monitors-alive");
  await page.goto(base + "/monitors/data");
  await expect(page.getByText("温室 1 号").first()).toBeVisible();
  await shot(page, "41-monitors-data");
  await page.goto(base + "/notify");
  await expect(page.getByText("温室の通知（Webhook）").first()).toBeVisible();
  await shot(page, "42-notify");

  // --- account and administration ---
  await page.goto(base + "/profile");
  await expect(page.getByRole("heading", { name: "プロフィール", level: 1 })).toBeVisible();
  await shot(page, "50-profile");
  for (const [p, name] of [
    ["/admin/users", "60-admin-users"],
    ["/admin/settings", "61-admin-settings"],
    ["/admin/import", "62-admin-import"],
    ["/admin/system", "63-admin-system"],
    ["/admin/backups", "64-admin-backups"],
  ] as const) {
    await page.goto(base + p);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByText("読み込み中").first()).toHaveCount(0);
    await page.waitForTimeout(300);
    await shot(page, name);
  }
  const reset = await ok<{ url: string }>(
    await api.post(base + "/api/t1/admin/users/" + String(hanako.id) + "/reset-link", {
      headers: write,
    }),
  );
  const invite = await ok<{ url: string }>(
    await api.post(base + "/api/t1/admin/invites", {
      headers: write,
      data: { email: "taro@example.invalid", role: "member" },
    }),
  );

  // --- help ---
  await page.goto(base + "/help");
  await expect(page.getByRole("heading", { name: "ヘルプ", level: 1 })).toBeVisible();
  await shot(page, "70-help");
  await page.getByRole("link", { name: "グラフの種類と見本" }).click();
  await expect(page.locator('[data-type="line"] [data-rendered-at]').first()).toBeAttached();
  await expect(page.locator('[data-type="map"] .tm-dot').first()).toBeVisible();
  await page.waitForTimeout(500);
  await shot(page, "71-help-charts");

  // --- logged out: public board, gallery, kiosk, links of the administrator ---
  const anon = await browser.newContext({
    locale: "ja-JP",
    timezoneId: "Asia/Tokyo",
    colorScheme: "light",
    viewport: { width: 1280, height: 900 },
  });
  const guest = await anon.newPage();
  problems.push(...(await watch(guest)));
  await guest.goto(base + "/gallery");
  await expect(guest.getByText("温室の様子").first()).toBeVisible();
  await guest.waitForTimeout(300);
  await shot(guest, "80-gallery");
  await guest.goto(boardUrl);
  await tilesDrawn(guest, tiles.length);
  await shot(guest, "81-public-board");
  await guest.goto(base + "/private");
  await expect(guest.getByRole("heading", { level: 1 })).toBeVisible();
  await shot(guest, "82-private");
  await guest.goto(reset.url.startsWith("http") ? reset.url : base + reset.url);
  await expect(guest.getByRole("heading", { level: 1 })).toBeVisible();
  await guest.waitForTimeout(300);
  await shot(guest, "83-password-reset");
  await guest.goto(invite.url.startsWith("http") ? invite.url : base + invite.url);
  await expect(guest.getByRole("heading", { level: 1 })).toBeVisible();
  await guest.waitForTimeout(300);
  await shot(guest, "84-invite");
  await guest.goto(kiosk.url.startsWith("http") ? kiosk.url : base + kiosk.url);
  await tilesDrawn(guest, tiles.length);
  await shot(guest, "85-kiosk");
  await anon.close();

  // Logging out last.
  await page.goto(base + "/logout");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await shot(page, "90-logged-out");

  writeFileSync(path.join(shots, "texts.json"), JSON.stringify(texts, null, 2));
  expect(problems, "CSP violations and page errors").toEqual([]);
});
