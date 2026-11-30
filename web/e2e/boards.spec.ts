// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Board and channel management against the real binary (M3 boards): a new
// board in editing mode, tiles of several types added with the wizard,
// moved and resized with the pointer and the keyboard, options changed,
// persistence after a reload; the channel settings round trip with the
// location map; device keys; key regeneration that makes the old write key
// fail (curl 403); deleting the data; the board settings. Screenshots of
// every new page go to e2e/screenshots/ (git-ignored).
import { expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test";
import { execFileSync } from "node:child_process";
import path from "node:path";
import { startServer, type Server } from "./server";

const shots = path.resolve(import.meta.dirname, "screenshots");
const email = "boards@example.invalid";
const password = "correct horse battery";

let server: Server | undefined;

test.beforeAll(async () => {
  server = await startServer();
});

test.afterAll(async () => {
  await server?.stop();
});

/**
 * shot saves a screenshot of the full page, or of the viewport only (fullPage
 * false) while the board editor is open: to capture beyond the viewport,
 * Chromium lays the page out at 1 x 1 px for a moment, the board page leaves
 * editing below 720 px (SPEC 4.5), and the editor comes back without its open
 * dialog or placeholder.
 */
async function shot(page: Page, name: string, fullPage = true) {
  await page.screenshot({ path: path.join(shots, "boards-" + name + ".png"), fullPage });
}

/** api calls the native API with the session of the page (CSRF header and Origin included). */
async function api(
  request: APIRequestContext,
  base: string,
  method: string,
  p: string,
  body?: unknown,
) {
  const r = await request.fetch(base + "/api/t1" + p, {
    method,
    headers: { "X-Tomoshibi-Request": "1", Origin: base },
    ...(body === undefined ? {} : { data: body }),
  });
  expect(r.status(), method + " " + p + ": " + (await r.text())).toBeLessThan(300);
  return r.status() === 204 ? null : ((await r.json()) as unknown);
}

/** ingest sends data the way a device or a curl command does and returns the HTTP status. */
function curlIngest(
  base: string,
  ch: number,
  writeKey: string,
  body: Record<string, unknown>,
): string {
  return execFileSync(
    "curl",
    [
      "-s",
      "-o",
      "/dev/null",
      "-w",
      "%{http_code}",
      "-H",
      "Content-Type: application/json",
      "--data-binary",
      JSON.stringify({ writeKey, ...body }),
      base + "/api/v2/channels/" + String(ch) + "/data",
    ],
    { encoding: "utf8" },
  );
}

async function attrs(tile: Locator) {
  return {
    left: Number(await tile.getAttribute("data-left")),
    top: Number(await tile.getAttribute("data-top")),
    width: Number(await tile.getAttribute("data-width")),
    height: Number(await tile.getAttribute("data-height")),
  };
}

interface ChartJSON {
  id: number;
  name: string;
  type: string;
  left: number;
  top: number;
  width: number;
  options: Record<string, unknown>;
}

test("boards and channels: editor, settings, device keys, key regeneration", async ({ page }) => {
  if (!server) {
    throw new Error("no server");
  }
  const base = server.url;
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
  const request = page.request;

  // Setup through the API: the instance owner, logged in, without map tiles.
  await api(request, base, "POST", "/setup", {
    code: server.setupCode,
    email,
    password,
    name: "ボード 担当",
    timezone: "Asia/Tokyo",
    mapTiles: "none",
  });
  const fields = Array.from({ length: 8 }, (_, i) => ({ name: "", color: String(i + 1) }));
  fields[0] = { name: "温度", color: "1" };
  fields[1] = { name: "湿度", color: "2" };
  const ch = (await api(request, base, "POST", "/channels", { name: "実験室", fields })) as {
    id: number;
  };
  const keys = (await api(request, base, "GET", "/channels/" + String(ch.id) + "/keys")) as {
    writeKey: string;
  };
  for (const [d1, d2] of [
    [21.5, 40],
    [22, 41],
    [22.5, 43],
  ]) {
    expect(curlIngest(base, ch.id, keys.writeKey, { d1, d2 })).toBe("200");
  }

  let boardId = 0;
  await test.step("create a board from the board list", async () => {
    await page.goto(base + "/boards");
    await expect(page.getByRole("heading", { name: "ボード", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "マイボード" })).toBeVisible();
    await expect(page.getByRole("link", { name: "実験室 のボード", exact: true })).toBeVisible();
    await shot(page, "01-list");
    await page.getByLabel("新しいボードの名前").fill("実験室の様子");
    await page.getByRole("button", { name: "ボードを作成" }).click();
    await expect(page).toHaveURL(/\/boards\/\d+\?edit$/);
    boardId = Number(/\/boards\/(\d+)/.exec(page.url())?.[1]);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("実験室の様子");
    await expect(page.getByRole("button", { name: "編集を終える" })).toBeVisible();
  });

  const tiles = page.locator("li[data-chart]:not([data-chart=new])");
  const addTile = async (type: string, setup: (d: Locator) => Promise<void>, shotName?: string) => {
    await page.getByRole("button", { name: "グラフを追加" }).click();
    const placeholder = page.locator("li[data-chart=new]");
    await expect(placeholder).toBeVisible();
    await page.getByRole("button", { name: "「新しいグラフ」の設定" }).click();
    const dialog = page.getByRole("dialog", { name: "グラフを追加" });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByLabel("チャネル", { exact: true })).toHaveValue(String(ch.id));
    await dialog.getByRole("radio", { name: type, exact: true }).check();
    if (shotName) {
      await shot(page, shotName + "-step1", false);
    }
    await dialog.getByRole("button", { name: "次へ" }).click();
    await setup(dialog);
    if (shotName) {
      await shot(page, shotName + "-step2", false);
    }
    await dialog.getByRole("button", { name: "追加", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(placeholder).toHaveCount(0);
  };

  await test.step("add tiles of several types with the wizard", async () => {
    await addTile(
      "折れ線グラフ",
      async (d) => {
        await d.getByLabel("グラフの名前").fill("温度");
        await expect(d.getByRole("combobox", { name: "温度（d1）" })).toHaveValue("0");
        await d.getByRole("combobox", { name: "湿度（d2）" }).selectOption("1");
      },
      "02-wizard",
    );
    await expect(tiles).toHaveCount(1);
    await addTile("メーター", async (d) => {
      // Options are grouped: a gauge's scale, then its colour bands.
      await d
        .getByRole("group", { name: "目盛りの範囲" })
        .getByLabel("最大値", { exact: true })
        .fill("50");
      await d.getByLabel("緑の範囲の始まり（%）").fill("0");
      await d.getByLabel("緑の範囲の終わり（%）").fill("60");
    });
    await addTile("数値表示", async (d) => {
      await d.getByRole("checkbox", { name: "湿度（d2）" }).check();
    });
    await expect(tiles).toHaveCount(3);
    expect(await attrs(tiles.nth(0))).toEqual({ left: 0, top: 0, width: 4, height: 3 });
    expect(await attrs(tiles.nth(1))).toEqual({ left: 4, top: 0, width: 4, height: 3 });
    expect(await attrs(tiles.nth(2))).toEqual({ left: 8, top: 0, width: 4, height: 3 });
    await shot(page, "03-editor", false);
  });

  /** dragBy drags a handle by whole grid cells with the mouse. */
  const dragBy = async (handle: Locator, dx: number, dy: number) => {
    // Mouse coordinates are those of the viewport: bring the handle to its middle.
    await handle.evaluate((el) => {
      el.scrollIntoView({ block: "center", inline: "center" });
    });
    const box = await page.getByRole("list", { name: "グラフの配置" }).boundingBox();
    const h = await handle.boundingBox();
    if (!box || !h) {
      throw new Error("no grid or handle");
    }
    const pitch = (box.width + 8) / 12;
    const x = h.x + h.width / 2;
    const y = h.y + h.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + dx * pitch, y + dy * pitch, { steps: 8 });
    await page.mouse.up();
  };
  const charts = async () =>
    (await api(request, base, "GET", "/boards/" + String(boardId) + "/charts")) as ChartJSON[];
  let ids: number[] = [];
  await test.step("move and resize with the pointer and the keyboard", async () => {
    ids = (await charts()).map((c) => c.id);
    const [a, b, c] = ids as [number, number, number];
    // Tile A: dragged by its handle three rows down.
    await dragBy(
      page
        .locator("li[data-chart='" + String(a) + "']")
        .getByRole("button", { name: "「温度」を動かす" }),
      0,
      3,
    );
    await expect(page.locator("li[data-chart='" + String(a) + "']")).toHaveAttribute(
      "data-top",
      "3",
    );
    // Tile B: resized from its corner, two columns wider and one row higher (the board height).
    await dragBy(page.locator("li[data-chart='" + String(b) + "'] button[data-resize=true]"), 2, 1);
    await expect(page.locator("li[data-chart='" + String(b) + "']")).toHaveAttribute(
      "data-width",
      "6",
    );
    await expect(page.locator("li[data-chart='" + String(c) + "']")).toHaveAttribute(
      "data-height",
      "4",
    );
    // Tile C: keyboard only (arrows move, Shift+arrows resize).
    const handleC = page.locator("li[data-chart='" + String(c) + "'] button[data-resize=false]");
    await handleC.focus();
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Shift+ArrowLeft");
    await page.keyboard.press("ArrowLeft");
    await expect(page.locator("li[data-chart='" + String(c) + "']")).toHaveAttribute(
      "data-left",
      "7",
    );
    await shot(page, "04-editor-moved", false);
    await expect
      .poll(async () => (await charts()).map((x) => [x.id, x.left, x.top, x.width]), {
        timeout: 15_000,
      })
      .toEqual([
        [a, 0, 3, 4],
        [b, 4, 0, 6],
        [c, 7, 2, 3],
      ]);
    await expect
      .poll(
        async () =>
          (
            (await api(request, base, "GET", "/boards/" + String(boardId))) as {
              chartHeight: number;
            }
          ).chartHeight,
      )
      .toBe(4);
  });

  await test.step("change the options of a tile", async () => {
    await page
      .locator("li[data-chart='" + String(ids[0]) + "']")
      .getByRole("button", { name: "「温度」の設定" })
      .click();
    const dialog = page.getByRole("dialog", { name: "グラフの設定" });
    await expect(dialog.getByLabel("グラフの名前")).toHaveValue("温度");
    await dialog.getByLabel("グラフの名前").fill("室温");
    await dialog.getByLabel("表示する件数").fill("50");
    await dialog.getByRole("radio", { name: "なめらかな折れ線グラフ" }).check();
    await shot(page, "05-chart-settings", false);
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("button", { name: "「室温」を動かす" })).toBeVisible();
  });

  await test.step("the layout and the options persist after a reload", async () => {
    await page.goto(base + "/boards/" + String(boardId));
    await expect(page.getByRole("button", { name: "編集", exact: true })).toBeVisible();
    const view = page.locator("li[data-chart]");
    await expect(view).toHaveCount(3);
    const [a, b, c] = ids as [number, number, number];
    expect(await attrs(page.locator("li[data-chart='" + String(a) + "']"))).toEqual({
      left: 0,
      top: 3,
      width: 4,
      height: 4,
    });
    expect(await attrs(page.locator("li[data-chart='" + String(b) + "']"))).toEqual({
      left: 4,
      top: 0,
      width: 6,
      height: 4,
    });
    expect(await attrs(page.locator("li[data-chart='" + String(c) + "']"))).toEqual({
      left: 7,
      top: 2,
      width: 3,
      height: 4,
    });
    const lineTile = page.locator("li[data-chart='" + String(a) + "']");
    await expect(lineTile.getByRole("heading")).toHaveText("室温");
    await expect(lineTile.locator("canvas").first()).toBeVisible();
    const stored = (await charts()).find((x) => x.id === a);
    expect(stored?.type).toBe("smooth");
    expect(stored?.options.n).toBe(50);
    expect(stored?.options.d2).toBe("1");
    const gauge = (await charts()).find((x) => x.id === b);
    expect(gauge?.options).toMatchObject({ d1: "0", v0Max: 50, GMin: 0, GMax: 60 });
    await shot(page, "06-board-view");
    await page.getByRole("button", { name: "編集", exact: true }).click();
    await expect(page.getByRole("list", { name: "グラフの配置" })).toBeVisible();
    await page.getByRole("button", { name: "編集を終える" }).click();
  });

  await test.step("delete a tile; add one through a moved and resized placeholder", async () => {
    const [, , c] = ids as [number, number, number];
    await page.getByRole("button", { name: "編集", exact: true }).click();
    const tileC = page.locator("li[data-chart='" + String(c) + "']");
    await tileC.getByRole("button", { name: /を削除$/ }).click();
    await page
      .getByRole("dialog", { name: "グラフを削除しますか？" })
      .getByRole("button", { name: "削除する" })
      .click();
    await expect(tileC).toHaveCount(0);
    await page.getByRole("button", { name: "グラフを追加" }).click();
    const ph = page.locator("li[data-chart=new]");
    // The first free area: right of the moved tile, below the gauge.
    await expect(ph).toHaveAttribute("data-top", "4");
    await expect(ph).toHaveAttribute("data-left", "4");
    // The corner of the placeholder: two columns wider, one row higher.
    await dragBy(ph.locator("button[data-resize=true]"), 2, 1);
    await expect(ph).toHaveAttribute("data-width", "6");
    await expect(ph).toHaveAttribute("data-height", "5");
    await ph.locator("button[data-resize=false]").focus();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    await expect(ph).toHaveAttribute("data-left", "6");
    await shot(page, "06b-placeholder", false);
    await page.getByRole("button", { name: "「新しいグラフ」の設定" }).click();
    const dialog = page.getByRole("dialog", { name: "グラフを追加" });
    await dialog.getByRole("radio", { name: "データ一覧", exact: true }).check();
    await dialog.getByRole("button", { name: "次へ" }).click();
    await dialog.getByRole("button", { name: "追加", exact: true }).click();
    await expect(dialog).toBeHidden();
    // The chart is created where the placeholder was; the board takes its height.
    await expect
      .poll(async () => (await charts()).map((x) => [x.type, x.left, x.top, x.width]))
      .toEqual([
        ["smooth", 0, 3, 4],
        ["gauge", 4, 0, 6],
        ["list", 6, 4, 6],
      ]);
    await expect
      .poll(
        async () =>
          (
            (await api(request, base, "GET", "/boards/" + String(boardId))) as {
              chartHeight: number;
            }
          ).chartHeight,
      )
      .toBe(5);
    await page.reload();
    await expect(page.locator("li[data-chart]")).toHaveCount(3);
    await expect(page.locator("li[data-chart]").first()).toHaveAttribute("data-height", "5");
  });

  await test.step("board settings", async () => {
    await page.getByRole("link", { name: "設定", exact: true }).click();
    await expect(page).toHaveURL(new RegExp("/boards/" + String(boardId) + "/settings$"));
    await expect(page.getByRole("heading", { name: "ボードの設定" })).toBeVisible();
    await page.getByLabel("説明", { exact: true }).fill("e2e のボード");
    await page.getByRole("radio", { name: /^一般公開/ }).check();
    await expect(page.getByRole("note")).toContainText("だれでも");
    await page.getByRole("radio", { name: /^メンバーに公開/ }).check();
    await expect(page.getByRole("link", { name: "共有" })).toHaveAttribute(
      "href",
      "/boards/" + String(boardId) + "/share",
    );
    await shot(page, "07-board-settings");
    await page.getByRole("button", { name: "保存", exact: true }).click();
    await expect(page.getByText("保存しました。")).toBeVisible();
    const b = (await api(request, base, "GET", "/boards/" + String(boardId))) as {
      visibility: string;
      description: string;
    };
    expect(b).toMatchObject({ visibility: "members", description: "e2e のボード" });
  });

  await test.step("channel settings round trip", async () => {
    await page.goto(base + "/channels");
    await page.getByRole("link", { name: "実験室 の設定" }).click();
    await expect(page.getByRole("heading", { name: "チャネルの設定" })).toBeVisible();
    await page.getByLabel("名前", { exact: true }).fill("温室");
    await page.getByLabel("d1 の名前").fill("温度 (°C)");
    await page.getByRole("group", { name: "d1 の色" }).getByRole("radio", { name: "色 3" }).check();
    await page.getByLabel("オンとみなす値").first().fill("1.5");
    // The map: a click places the marker and fills the inputs.
    const map = page.getByTestId("location-map");
    await expect(map).toBeVisible();
    await map.click({ position: { x: 200, y: 120 } });
    await expect(page.getByLabel("緯度")).not.toHaveValue("");
    // The inputs are the keyboard way; synthetic coordinates.
    await page.getByLabel("緯度").fill("10.5");
    await page.getByLabel("経度").fill("20.25");
    await page.getByLabel("写真のリンク").fill("https://example.invalid/photo.png");
    await page.getByLabel("キーなしでデータを読めるようにする", { exact: false }).check();
    await page.getByRole("radio", { name: "UTC（世界協定時）" }).check();
    await page.getByLabel("1 日に受け付ける件数").fill("5000");
    await shot(page, "08-channel-settings");
    await page.getByRole("button", { name: "保存", exact: true }).click();
    await expect(page.getByText("保存しました。")).toBeVisible();
    await page.reload();
    await expect(page.getByLabel("名前", { exact: true })).toHaveValue("温室");
    await expect(page.getByLabel("d1 の名前")).toHaveValue("温度 (°C)");
    await expect(
      page.getByRole("group", { name: "d1 の色" }).getByRole("radio", { name: "色 3" }),
    ).toBeChecked();
    await expect(page.getByLabel("オンとみなす値").first()).toHaveValue("1.5");
    await expect(page.getByLabel("緯度")).toHaveValue("10.5");
    await expect(page.getByLabel("経度")).toHaveValue("20.25");
    await expect(page.getByLabel("写真のリンク")).toHaveValue("https://example.invalid/photo.png");
    await expect(page.getByRole("radio", { name: "UTC（世界協定時）" })).toBeChecked();
    await expect(page.getByLabel("1 日に受け付ける件数")).toHaveValue("5000");
    const c = (await api(request, base, "GET", "/channels/" + String(ch.id))) as Record<
      string,
      unknown
    >;
    expect(c).toMatchObject({
      name: "温室",
      public: true,
      createdZone: "utc",
      location: [20.25, 10.5],
      thresholds: { d1: 1.5 },
    });
  });

  await test.step("device keys", async () => {
    await page.getByRole("link", { name: "デバイスキー" }).first().click();
    await expect(page.getByRole("heading", { name: "デバイスキー", level: 1 })).toBeVisible();
    for (const key of ["node-01", "ノード02"]) {
      await page.getByRole("button", { name: "温室 にデバイスキーを追加" }).click();
      const dialog = page.getByRole("dialog", { name: "温室 にデバイスキーを追加" });
      await dialog.getByLabel("デバイスキー").fill(key);
      if (key === "node-01") {
        await shot(page, "09-device-key-dialog");
      }
      await dialog.getByRole("button", { name: "追加する" }).click();
      await expect(dialog).toBeHidden();
      await expect(page.getByText("デバイスキー " + key + " を追加しました。")).toBeVisible();
    }
    await page.getByRole("button", { name: "温室 のデバイスキー node-01 を削除" }).click();
    await page
      .getByRole("dialog", { name: "デバイスキーを削除しますか？" })
      .getByRole("button", { name: "削除する" })
      .click();
    await expect(page.getByText("デバイスキー node-01 を削除しました。")).toBeVisible();
    await shot(page, "10-device-keys");
    await page.reload();
    const row = page.locator("tr[data-channel='" + String(ch.id) + "']");
    await expect(row.locator("code")).toHaveText(["ノード02"]);
  });

  await test.step("regenerating the write key makes the old one fail", async () => {
    await page.goto(base + "/channels/" + String(ch.id) + "/settings");
    await page.getByRole("button", { name: "ライトキーを再発行" }).click();
    const dialog = page.getByRole("dialog", { name: "ライトキーを再発行しますか？" });
    await expect(dialog).toContainText("すぐに使えなくなります");
    await shot(page, "11-regenerate-confirm");
    await dialog.getByRole("button", { name: "再発行する" }).click();
    const fresh = page.getByTestId("new-key");
    await expect(fresh).toHaveText(/^[0-9a-f]{16}$/);
    const newKey = (await fresh.textContent()) ?? "";
    expect(newKey).not.toBe(keys.writeKey);
    expect(curlIngest(base, ch.id, keys.writeKey, { d1: 23 })).toBe("403");
    expect(curlIngest(base, ch.id, newKey, { d1: 23 })).toBe("200");
    await shot(page, "12-regenerated");
  });

  await test.step("delete all data of the channel", async () => {
    await page.getByRole("button", { name: "すべてのデータを削除" }).click();
    await page
      .getByRole("dialog", { name: "すべてのデータを削除しますか？" })
      .getByRole("button", { name: "削除する" })
      .click();
    await expect(page.getByText("データを削除しました。")).toBeVisible();
    const data = (await api(request, base, "GET", "/charts/" + String(ids[0]) + "/data")) as {
      rows: unknown[];
    };
    expect(data.rows).toHaveLength(0);
  });

  expect(violations, "Content Security Policy violations").toEqual([]);
  expect(pageErrors, "uncaught page errors").toEqual([]);
});
