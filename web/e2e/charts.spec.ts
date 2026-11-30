// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// The chart package against the real binary: the chart samples page
// (/help/charts) draws every chart type of SPEC 4.7 with built-in data in
// the light and the dark theme (screenshots of the page and of each type
// go to e2e/screenshots/), the list edits and the map popups work, the
// speed check draws 12 tiles of 3000 points, and the series, aggregation
// and point-edit endpoints answer as the charts expect.
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { writeFileSync } from "node:fs";
import { crc32, deflateSync } from "node:zlib";
import path from "node:path";
import { startServer, type Server } from "./server";

const shots = path.resolve(import.meta.dirname, "screenshots");
const email = "owner@example.invalid";
const password = "correct horse battery";

const echartsTypes = [
  "line",
  "smooth",
  "column",
  "stackedcolumn",
  "scatter",
  "timeline",
  "bar",
  "state",
  "boxplot",
];
const allTypes = [...echartsTypes, "map", "gauge", "number", "list", "loc", "photo"];

let server: Server | undefined;

test.beforeAll(async ({ request }) => {
  server = await startServer();
  // First-run setup through the API, without map tiles (offline mode).
  const r = await request.post(server.url + "/api/t1/setup", {
    headers: { "X-Tomoshibi-Request": "1" },
    data: {
      code: server.setupCode,
      email,
      password,
      name: "灯 管理者",
      timezone: "Asia/Tokyo",
      mapTiles: "none",
    },
  });
  expect(r.status()).toBe(201);
});

test.afterAll(async () => {
  await server?.stop();
});

async function shot(page: Page, name: string) {
  await page.screenshot({ path: path.join(shots, name + ".png"), fullPage: true });
}

/** watch collects CSP violations and uncaught errors of a page. */
async function watch(page: Page) {
  const violations: string[] = [];
  const errors: string[] = [];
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
  page.on("pageerror", (err) => errors.push(err.message));
  return { violations, errors };
}

/** drawn waits until every sample of the page shows its chart. */
async function drawn(page: Page) {
  for (const type of echartsTypes) {
    const box = page.locator(`[data-type="${type}"]`);
    await expect(box.locator("canvas").first()).toBeVisible();
    await expect(box.locator("[data-rendered-at]").first()).toBeAttached();
  }
  await expect(page.locator('[data-type="gauge"] [data-rendered-at]')).toHaveCount(3);
  await expect(page.locator('[data-type="map"] .tm-dot')).toHaveCount(60);
  await expect(page.locator('[data-type="loc"] .tm-dot')).toHaveCount(1);
  await expect(page.locator('[data-type="number"] li')).toHaveCount(2);
  await expect(page.locator('[data-type="list"] tbody tr')).toHaveCount(30);
  const img = page.locator('[data-type="photo"] img');
  await expect(img).toBeVisible();
  await expect
    .poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth))
    .toBeGreaterThan(0);
}

async function shootTypes(page: Page, theme: string) {
  for (const type of allTypes) {
    const card = page.locator(`[data-sample="${type}"]`);
    await card.scrollIntoViewIfNeeded();
    await card.screenshot({ path: path.join(shots, `22-sample-${theme}-${type}.png`) });
  }
}

test("chart samples: every chart type in the light and the dark theme", async ({ page }) => {
  if (!server) {
    throw new Error("no server");
  }
  const w = await watch(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(server.url + "/help/charts");
  await expect(page.getByRole("heading", { level: 1, name: "グラフの種類と見本" })).toBeVisible();
  await expect(page).toHaveTitle("グラフの種類と見本 - Tomoshibi");
  for (const name of [
    "折れ線グラフ",
    "なめらかな折れ線グラフ",
    "縦棒グラフ",
    "積み上げ縦棒グラフ",
    "散布図",
    "地図",
    "稼働状況",
    "メーター",
    "現在値の棒グラフ",
    "数値表示",
    "データ一覧",
    "状態表示",
    "箱ひげ図",
    "設置場所の地図",
    "写真",
  ]) {
    await expect(page.getByRole("heading", { level: 2, name, exact: true })).toBeVisible();
  }
  await drawn(page);
  await expect(page.locator('[data-type="line"] [role="img"]')).toHaveAttribute(
    "aria-label",
    /折れ線グラフ。気温, 湿度。144 件のデータ。/,
  );
  await expect(page.locator('[data-type="number"]')).toContainText("21.4");
  await expect(page.locator('[data-type="map"]')).toContainText("気温");
  await shot(page, "20-chart-samples-light");
  await shootTypes(page, "light");

  await test.step("tooltip of the line chart with a comment", async () => {
    const box = page.locator('[data-type="line"]');
    await box.scrollIntoViewIfNeeded();
    const b = await box.boundingBox();
    if (!b) {
      throw new Error("no box");
    }
    // 08:00 of 24 hours, where the sample has a comment.
    await page.mouse.move(b.x + 34 + (b.width - 76) * (8 / 24), b.y + b.height / 2);
    await page.waitForTimeout(300);
    await box.screenshot({ path: path.join(shots, "23-line-tooltip.png") });
  });

  await test.step("map popup", async () => {
    const dot = page.locator('[data-type="map"] .tm-dot').nth(30);
    await dot.scrollIntoViewIfNeeded();
    await dot.click();
    const popup = page.locator('[data-type="map"] .tm-popup');
    await expect(popup).toBeVisible();
    await expect(popup).toContainText("2026/11/30");
    await expect(popup).toContainText("窓を開けた");
    await page.waitForTimeout(400); // the popup fades in
    await page
      .locator('[data-sample="map"]')
      .screenshot({ path: path.join(shots, "24-map-popup.png") });
    await page.keyboard.press("Escape");
  });

  await test.step("list: hide a row and edit a comment (kept in the page)", async () => {
    const list = page.locator('[data-type="list"]');
    await list.scrollIntoViewIfNeeded();
    const first = list.locator("tbody tr").first();
    const show = first.getByRole("checkbox");
    await expect(show).toBeChecked();
    await show.uncheck();
    await expect(show).not.toBeChecked();
    await first.getByRole("button", { name: /のコメントを編集$/ }).click();
    const input = first.getByRole("textbox");
    await input.fill("見本のコメント");
    await input.press("Enter");
    await expect(first).toContainText("見本のコメント");
    await page
      .locator('[data-sample="list"]')
      .screenshot({ path: path.join(shots, "25-list-edited.png") });
  });

  await test.step("dark theme", async () => {
    await page.getByRole("combobox", { name: "表示テーマ" }).selectOption("dark");
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await page.waitForTimeout(400);
    await drawn(page);
    await shot(page, "21-chart-samples-dark");
    await shootTypes(page, "dark");
    await page.getByRole("combobox", { name: "表示テーマ" }).selectOption("light");
  });

  await test.step("narrow screen", async () => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.waitForTimeout(300);
    await shot(page, "26-chart-samples-narrow");
    await page.setViewportSize({ width: 1280, height: 900 });
  });

  await test.step("English", async () => {
    await page.getByRole("combobox", { name: "表示言語" }).selectOption("en");
    await expect(
      page.getByRole("heading", { level: 1, name: "Chart types and samples" }),
    ).toBeVisible();
    await expect(
      page.getByRole("heading", { level: 2, name: "Box plot", exact: true }),
    ).toBeVisible();
    await page.getByRole("combobox", { name: "Language" }).selectOption("ja");
  });

  expect(w.violations, "Content Security Policy violations").toEqual([]);
  expect(w.errors, "uncaught page errors").toEqual([]);
});

test("speed check: 12 tiles of 3000 points stay interactive", async ({ page }) => {
  if (!server) {
    throw new Error("no server");
  }
  const w = await watch(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.addInitScript(() => {
    const longTasks: number[] = [];
    (window as unknown as { __longTasks: number[] }).__longTasks = longTasks;
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) {
        longTasks.push(e.duration);
      }
    }).observe({ type: "longtask", buffered: true });
  });
  await page.goto(server.url + "/help/charts?bench=12x3000");
  const charts = page.locator("[data-bench] [data-rendered-at]");
  await expect(charts).toHaveCount(12, { timeout: 60_000 });
  const firstPaint = await page.evaluate(() =>
    Math.max(
      ...[...document.querySelectorAll<HTMLElement>("[data-rendered-at]")].map((e) =>
        Number(e.dataset.renderedAt),
      ),
    ),
  );
  const tasks = () =>
    page.evaluate(() => {
      const t = (window as unknown as { __longTasks: number[] }).__longTasks;
      const out = [...t];
      t.length = 0;
      return out;
    });
  const loadTasks = await tasks();

  // Theme switch: every tile redraws.
  const before = await page.evaluate(() => performance.now());
  await page.getByRole("combobox", { name: "表示テーマ" }).selectOption("dark");
  await expect
    .poll(
      () =>
        page.evaluate(
          (t0) =>
            [...document.querySelectorAll<HTMLElement>("[data-bench] [data-rendered-at]")].filter(
              (e) => Number(e.dataset.renderedAt) > t0,
            ).length,
          before,
        ),
      { timeout: 30_000 },
    )
    .toBe(12);
  const redraw =
    (await page.evaluate(() =>
      Math.max(
        ...[...document.querySelectorAll<HTMLElement>("[data-bench] [data-rendered-at]")].map((e) =>
          Number(e.dataset.renderedAt),
        ),
      ),
    )) - before;
  const themeTasks = await tasks();

  // Hover across three tiles: tooltips follow the pointer.
  const hoverStart = Date.now();
  for (let k = 0; k < 3; k++) {
    const b = await page.locator("[data-bench]").nth(k).boundingBox();
    if (!b) {
      throw new Error("no tile");
    }
    for (let i = 0; i <= 20; i++) {
      await page.mouse.move(b.x + 20 + ((b.width - 40) * i) / 20, b.y + b.height / 2);
    }
  }
  const hoverMs = Date.now() - hoverStart;
  const hoverTasks = await tasks();
  await shot(page, "27-bench-12x3000");
  await page.getByRole("combobox", { name: "表示テーマ" }).selectOption("light");

  // The heaviest kind: 12 maps of 3000 located points (canvas markers).
  const mapStart = Date.now();
  await page.goto(server.url + "/help/charts?bench=12x3000&kind=map");
  await expect(page.locator('[data-markers="3000"]')).toHaveCount(12, { timeout: 60_000 });
  const mapLoadMs = Date.now() - mapStart;
  const mapLoadTasks = await tasks();
  const m = await page.locator("[data-bench]").first().boundingBox();
  if (!m) {
    throw new Error("no map");
  }
  await page.mouse.move(m.x + m.width / 2, m.y + m.height / 2);
  await page.mouse.wheel(0, -300);
  await page.waitForTimeout(500);
  await page.mouse.down();
  await page.mouse.move(m.x + m.width / 2 + 60, m.y + m.height / 2 + 30, { steps: 10 });
  await page.mouse.up();
  const mapPanTasks = await tasks();
  await shot(page, "28-bench-12x3000-map");

  const result = {
    tiles: 12,
    pointsPerTile: 3000,
    mapsLoadedMs: mapLoadMs,
    longTasksDuringMapLoad: mapLoadTasks.map(Math.round),
    longestTaskDuringMapZoomAndPanMs: Math.round(Math.max(0, ...mapPanTasks)),
    allDrawnMsAfterNavigationStart: Math.round(firstPaint),
    longTasksDuringLoad: loadTasks.map(Math.round),
    themeRedrawMs: Math.round(redraw),
    longTasksDuringThemeRedraw: themeTasks.map(Math.round),
    hover63MovesMs: hoverMs,
    longestTaskDuringHoverMs: Math.round(Math.max(0, ...hoverTasks)),
  };
  console.log("speed check " + JSON.stringify(result));
  writeFileSync(path.join(shots, "bench-12x3000.json"), JSON.stringify(result, null, 2) + "\n");
  // Interactive: the whole board redraws in well under two seconds and
  // no single task blocks the page for long while the pointer moves.
  expect(result.themeRedrawMs).toBeLessThan(2000);
  expect(result.longestTaskDuringHoverMs).toBeLessThan(200);
  expect(result.longestTaskDuringMapZoomAndPanMs).toBeLessThan(200);
  expect(w.violations, "Content Security Policy violations").toEqual([]);
  expect(w.errors, "uncaught page errors").toEqual([]);
});

/**
 * tilePng makes a 256 x 256 PNG standing in for the tile server's images:
 * light grey with a darker first row and column, so that the tile grid
 * shows in the screenshot.
 */
function tilePng(): Buffer {
  const size = 256;
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(type, "ascii"), data]);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(crc32(body));
    return Buffer.concat([len, body, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 2; // RGB
  const rows: Buffer[] = [];
  for (let y = 0; y < size; y++) {
    const row = Buffer.alloc(1 + size * 3);
    for (let x = 0; x < size; x++) {
      row.fill(x === 0 || y === 0 ? 0xb8 : 0xe4, 1 + x * 3, 4 + x * 3);
    }
    rows.push(row);
  }
  const signature = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
  return Buffer.concat([
    signature,
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(Buffer.concat(rows))),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

test("map tiles from the tile server (osm) under the CSP", async ({ page, request }) => {
  const osm = await startServer();
  try {
    const r = await request.post(osm.url + "/api/t1/setup", {
      headers: { "X-Tomoshibi-Request": "1" },
      data: { code: osm.setupCode, email, password, timezone: "Asia/Tokyo", mapTiles: "osm" },
    });
    expect(r.status()).toBe(201);
    const meta = await json<{ map: { tiles: string; tileUrl: string } }>(
      await request.get(osm.url + "/api/t1/meta"),
    );
    expect(meta.map.tiles).toBe("osm");
    const host = new URL(meta.map.tileUrl.replace(/\{[a-z]\}/g, "0")).origin;
    // No test reaches the real tile server: its images are answered here.
    let tiles = 0;
    const tile = tilePng();
    await page.route(host + "/**", (route) => {
      tiles++;
      return route.fulfill({ status: 200, contentType: "image/png", body: tile });
    });
    const w = await watch(page);
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(osm.url + "/help/charts");
    const map = page.locator('[data-type="map"]');
    await map.scrollIntoViewIfNeeded();
    await expect(map.locator(".leaflet-tile-loaded").first()).toBeAttached();
    await expect(page.locator('[data-type="loc"] .leaflet-tile-loaded').first()).toBeAttached();
    await expect(map.locator(".leaflet-control-attribution")).toContainText("OpenStreetMap");
    await expect(map.locator(".tm-offline")).toHaveCount(0);
    expect(tiles).toBeGreaterThan(0);
    await page
      .locator('[data-sample="map"]')
      .screenshot({ path: path.join(shots, "29-map-osm-tiles.png") });
    expect(w.violations, "Content Security Policy violations").toEqual([]);
    expect(w.errors, "uncaught page errors").toEqual([]);
  } finally {
    await osm.stop();
  }
});

async function json<T>(r: Awaited<ReturnType<APIRequestContext["get"]>>): Promise<T> {
  expect(r.ok(), await r.text()).toBe(true);
  return (await r.json()) as T;
}

test("series, aggregation and point edits on the real server", async ({ request }) => {
  if (!server) {
    throw new Error("no server");
  }
  const base = server.url + "/api/t1";
  const write = { headers: { "X-Tomoshibi-Request": "1" } };
  const r = await request.post(base + "/session", { ...write, data: { email, password } });
  expect(r.status()).toBe(200);
  const ch = await json<{ id: number }>(await request.post(base + "/channels", write));
  const keys = await json<{ writeKey: string }>(
    await request.get(base + `/channels/${String(ch.id)}/keys`),
  );
  const day = "2026-11-30T03:";
  const post = await request.post(server.url + "/api/v2/channels/" + String(ch.id) + "/dataarray", {
    data: {
      writeKey: keys.writeKey,
      data: [
        { created: day + "01:00.000Z", d1: 1, d2: 10 },
        { created: day + "05:00.000Z", d1: 3 },
        { created: day + "21:00.000Z", d1: 5, d2: 30, cmnt: "x" },
      ],
    },
  });
  expect(post.status()).toBe(200);
  const series = base + `/channels/${String(ch.id)}/series`;
  const rows = await json<{ rows: { ts: number; seq: number; comment?: string }[] }>(
    await request.get(series + "?n=10"),
  );
  expect(rows.rows).toHaveLength(3);
  const agg = await json<{
    rows: unknown[];
    buckets: { start: string; values: Record<string, number> }[];
  }>(await request.get(series + "?bucket_min=20&agg=average&tz=Asia/Tokyo"));
  expect(agg.rows).toEqual([]);
  expect(agg.buckets.map((b) => [b.start, b.values.d1, b.values.d2])).toEqual([
    ["2026-11-30T03:00:00.000Z", 2, 10],
    ["2026-11-30T03:20:00.000Z", 5, 30],
  ]);
  const oldest = rows.rows[2] as { ts: number; seq: number };
  const row = base + `/channels/${String(ch.id)}/points/${String(oldest.ts)}/${String(oldest.seq)}`;
  const edited = await json<{ comment?: string; hidden?: boolean }>(
    await request.patch(row, { ...write, data: { comment: "較正済み", hidden: true } }),
  );
  expect(edited).toMatchObject({ comment: "較正済み", hidden: true });
  // Without the request header the edit is refused (CSRF rule).
  expect((await request.patch(row, { data: { hidden: false } })).status()).toBe(403);
  const after = await json<{ buckets: { values: Record<string, number> }[] }>(
    await request.get(series + "?bucket_min=20&agg=sum&tz=Asia/Tokyo"),
  );
  expect(after.buckets[0]?.values.d1).toBe(3); // the hidden row is left out
});
