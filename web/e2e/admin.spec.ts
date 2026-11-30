// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Administration, accounts and imports against the real binary: an
// administrator creates a member who then logs in; an invitation and a
// password reset link are used; a channel is imported with its id and keys
// and a device (curl) posts with them; a CSV export is imported into
// another channel with the same values and the import is undone; a backup
// is made and downloaded; a settings change takes effect. Screenshots of
// every new page go to e2e/screenshots/ (git-ignored).
import { expect, test, type Page } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { startServer, type Server } from "./server";

const shots = path.resolve(import.meta.dirname, "screenshots");
const admin = {
  email: "owner@example.invalid",
  password: "correct horse battery",
  name: "灯 管理者",
};
const member = { email: "member@example.invalid", password: "member password 1", name: "メンバー" };
// Synthetic keys of the clean-room allow-list (CLEANROOM.md).
const importedWriteKey = "a1b2c3d4e5f60718";
const importedReadKey = "b2c3d4e5f6071829";

let server: Server | undefined;

test.beforeAll(async () => {
  server = await startServer();
});

test.afterAll(async () => {
  await server?.stop();
});

async function shot(page: Page, name: string) {
  await page.screenshot({ path: path.join(shots, "admin-" + name + ".png"), fullPage: true });
}

async function login(page: Page, base: string, who: { email: string; password: string }) {
  await page.goto(base + "/login");
  await page.getByLabel("メールアドレス").fill(who.email);
  await page.getByLabel("パスワード").fill(who.password);
  await page.getByRole("button", { name: "ログイン" }).click();
  await expect(page).toHaveURL(/\/channels$/);
}

async function logout(page: Page, label: string) {
  await page.locator("summary").filter({ hasText: label }).click();
  await page.getByRole("button", { name: "ログアウト" }).click();
  await expect(page).toHaveURL(/\/login$/);
}

test("administration: users, invitations, imports, backups and settings", async ({ page }) => {
  if (!server) {
    throw new Error("no server");
  }
  const srv = server;
  const base = srv.url;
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
  const api = page.request;
  const state = { headers: { "X-Tomoshibi-Request": "1" } };

  await test.step("first-run setup (API) and the admin menu", async () => {
    const r = await api.post(base + "/api/t1/setup", {
      ...state,
      data: {
        code: srv.setupCode,
        email: admin.email,
        password: admin.password,
        name: admin.name,
        mapTiles: "none",
      },
    });
    expect(r.status()).toBe(201);
    await page.goto(base + "/channels");
    await expect(page.getByRole("heading", { name: "マイチャネル" })).toBeVisible();
    await page.getByRole("link", { name: "管理" }).click();
    await expect(page).toHaveURL(/\/admin\/users$/);
    await expect(page.getByRole("heading", { name: "ユーザー", level: 1 })).toBeVisible();
    await expect(page.getByRole("row")).toHaveCount(2);
    await shot(page, "01-users");
  });

  await test.step("the administrator creates a member, who logs in", async () => {
    await page.getByRole("button", { name: "ユーザーを追加" }).click();
    const dialog = page.getByRole("dialog", { name: "ユーザーを追加" });
    await dialog.getByLabel("メールアドレス").fill(member.email);
    await dialog.getByLabel("表示名（任意）").fill(member.name);
    await dialog.getByLabel("パスワード（任意）").fill(member.password);
    await expect(dialog.getByLabel("権限")).toHaveValue("member");
    await shot(page, "02-add-user");
    await dialog.getByRole("button", { name: "作成" }).click();
    await expect(dialog).toBeHidden();
    const row = page.getByRole("row", { name: new RegExp(member.name) });
    await expect(row).toContainText(member.email);
    await expect(row).toContainText("メンバー");
    await logout(page, admin.name);
    await login(page, base, member);
    await expect(page.getByRole("link", { name: "管理" })).toHaveCount(0);
    await page.goto(base + "/admin/users");
    await expect(page.getByText("このページは管理者だけが使えます。")).toBeVisible();
    await page.goto(base + "/profile");
    await expect(page.getByRole("heading", { name: "プロフィール", level: 1 })).toBeVisible();
    await page.getByRole("button", { name: "ユーザーキーを作成" }).click();
    await expect(page.locator("code[data-revealed=true]")).toHaveText(/^[0-9a-f]{18}$/);
    await expect(page.getByText("この端末")).toBeVisible();
    await shot(page, "03-profile");
    await logout(page, member.name);
  });

  await test.step("an invitation link creates an account", async () => {
    await login(page, base, admin);
    await page.goto(base + "/admin/users");
    await page.getByRole("button", { name: "招待リンクを作る" }).click();
    const dialog = page.getByRole("dialog", { name: "招待リンクを作る" });
    await dialog.getByLabel("メールアドレス").fill("guest@example.invalid");
    await dialog.getByLabel("権限").selectOption("viewer");
    await dialog.getByRole("button", { name: "招待リンクを作る" }).click();
    await expect(dialog.getByText("メールは送っていません。")).toBeVisible();
    const link = await dialog.getByLabel("招待のリンク").inputValue();
    expect(link).toMatch(/\/invite\?t=[0-9a-f]{64}$/);
    await shot(page, "04-invite-link");
    await dialog.getByRole("button", { name: "閉じる" }).click();
    await logout(page, admin.name);
    await page.goto(link);
    await expect(page.getByRole("heading", { name: "招待の受け入れ" })).toBeVisible();
    await page.getByLabel("表示名（任意）").fill("ゲスト");
    await page.getByLabel("パスワード", { exact: true }).fill("guest password 1");
    await page.getByLabel("パスワード（確認）").fill("guest password 1");
    await shot(page, "05-invite");
    await page.getByRole("button", { name: "アカウントを作成" }).click();
    await expect(page).toHaveURL(/\/channels$/);
    await logout(page, "ゲスト");
  });

  await test.step("a reset link sets a new password", async () => {
    await login(page, base, admin);
    await page.goto(base + "/admin/users");
    await page
      .getByRole("button", { name: member.email + " のパスワード再設定リンクを作る" })
      .click();
    const dialog = page.getByRole("dialog", { name: member.email + " のパスワード再設定" });
    await dialog.getByRole("button", { name: "リンクを作る" }).click();
    const link = await dialog.getByLabel("パスワード再設定のリンク").inputValue();
    expect(link).toMatch(/\/password\/reset\?t=[0-9a-f]{64}$/);
    await dialog.getByRole("button", { name: "閉じる" }).click();
    await logout(page, admin.name);
    await page.goto(link);
    await page.getByLabel("新しいパスワード").fill("member password 2");
    await page.getByLabel("パスワード（確認）").fill("member password 2");
    await shot(page, "06-reset");
    await page.getByRole("button", { name: "パスワードを設定" }).click();
    await expect(page.getByText("パスワードを設定しました。")).toBeVisible();
    member.password = "member password 2";
    await login(page, base, member);
    await logout(page, member.name);
  });

  await test.step("pages without a session explain themselves", async () => {
    await page.goto(base + "/signup");
    await expect(
      page.getByText("自分でアカウントを作ることはできません", { exact: false }),
    ).toBeVisible();
    await shot(page, "07-signup-closed");
    await page.goto(base + "/signup/sent");
    await expect(page.getByRole("heading", { name: "確認メールを送りました" })).toBeVisible();
    await shot(page, "07b-signup-sent");
    await page.goto(base + "/login");
    await page.getByRole("link", { name: "パスワードを忘れた場合" }).click();
    await expect(
      page.getByText("このサーバーはメールを送れません。", { exact: false }),
    ).toBeVisible();
    await shot(page, "08-forgot");
    await page.goto(base + "/activate?t=" + "0".repeat(64));
    await page.getByRole("button", { name: "アカウントを有効にする" }).click();
    await expect(page.getByRole("alert")).toHaveText(
      "このリンクは使えません。有効期限が切れたか、すでに使われています。",
    );
    await shot(page, "09-activate");
  });

  await test.step("a channel is imported with its id and keys; a curl post with them succeeds", async () => {
    await login(page, base, admin);
    await page.goto(base + "/admin/import");
    await expect(page.getByRole("heading", { name: "チャネルの取り込み", level: 1 })).toBeVisible();
    await page.getByLabel("チャネル番号").fill("70001");
    await page.getByLabel("持ち主のメールアドレス").fill(member.email);
    await page.getByLabel("ライトキー").fill(importedWriteKey);
    await page.getByLabel("リードキー（任意）").fill(importedReadKey);
    await page.getByLabel("チャネル名（任意）").fill("温室");
    await page.getByLabel("d1", { exact: true }).fill("温度");
    await page.getByLabel("デバイスキー（任意）").fill("AA:BB:CC:DD:EE:01");
    await page.getByRole("button", { name: "取り込む" }).first().click();
    await expect(page.getByText("チャネル 1 件を取り込みました。", { exact: false })).toBeVisible();
    await expect(page.getByRole("row", { name: /70001/ })).toContainText("作成");
    await shot(page, "10-import-channel");
    // The device of that channel posts with its old keys, unchanged.
    const out = execFileSync("curl", [
      "-sS",
      "-w",
      "\n%{http_code}",
      "-H",
      "Content-Type: application/json",
      "--data-binary",
      JSON.stringify({ writeKey: importedWriteKey, d1: 23.5 }),
      base + "/api/v2/channels/70001/data",
    ]).toString();
    expect(out).toBe("OK\n200");
    const read = await api.get(
      base + "/api/v2/channels/70001/data?readKey=" + importedReadKey + "&n=1",
    );
    expect(read.status()).toBe(200);
    expect(JSON.stringify(await read.json())).toContain('"d1":23.5');
    // The same id again is rejected, never renumbered.
    await page.getByRole("button", { name: "取り込む" }).first().click();
    await expect(page.getByRole("row", { name: /70001/ })).toContainText("取り込めません");
  });

  await test.step("CSV round trip: export one channel, import into another, undo", async () => {
    const make = async () => {
      const r = await api.post(base + "/api/t1/channels", {
        ...state,
        data: { name: "", fields: undefined },
      });
      expect(r.status()).toBe(201);
      return ((await r.json()) as { id: number }).id;
    };
    const a = await make();
    const b = await make();
    const fields = Array.from({ length: 8 }, (_, i) => ({ name: "", color: String(i + 1) }));
    fields[0] = { name: "温度", color: "1" };
    fields[1] = { name: "湿度", color: "2" };
    expect(
      (
        await api.patch(base + "/api/t1/channels/" + String(a), {
          ...state,
          data: { name: "元のチャネル", fields },
        })
      ).status(),
    ).toBe(200);
    const keys = (await (
      await api.get(base + "/api/t1/channels/" + String(a) + "/keys")
    ).json()) as { writeKey: string };
    const points = [
      { created: "2026-11-01T00:00:00.000Z", d1: 21.5, d2: 40 },
      { created: "2026-11-01T00:10:00.000Z", d1: -3.25, d2: 41.125, cmnt: "door, open" },
      { created: "2026-11-01T00:20:00.000Z", d2: 1e-7 },
    ];
    const bulk = await api.post(base + "/api/v2/channels/" + String(a) + "/dataarray", {
      data: { writeKey: keys.writeKey, data: points },
    });
    expect(bulk.status()).toBe(200);
    await page.goto(base + "/channels");
    await page.getByRole("button", { name: "元のチャネル のデータを CSV でダウンロード" }).click();
    const exportDialog = page.getByRole("dialog", { name: "CSV ダウンロード" });
    await exportDialog.getByLabel("すべてのデータ").check();
    await exportDialog.getByLabel("UTC（世界協定時）").check();
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      exportDialog.getByRole("button", { name: "ダウンロード" }).click(),
    ]);
    const file = path.join(
      mkdtempSync(path.join(tmpdir(), "tomoshibi-e2e-csv-")),
      download.suggestedFilename(),
    );
    await download.saveAs(file);
    const original = readFileSync(file, "utf8");
    expect(original.split("\r\n")).toHaveLength(5);

    await page
      .getByRole("button", { name: "チャネル " + String(b) + " に CSV を取り込む" })
      .click();
    const dialog = page.getByRole("dialog", { name: "CSV の取り込み" });
    await dialog.getByLabel("CSV ファイル").setInputFiles(file);
    await expect(dialog.getByLabel("時刻のタイムゾーン")).toHaveValue("Asia/Tokyo");
    await dialog.getByRole("button", { name: "内容を確認" }).click();
    await expect(dialog.getByText("3 行のデータ", { exact: false })).toBeVisible();
    await expect(dialog.getByRole("columnheader", { name: "温度" })).toBeVisible();
    await expect(dialog.getByRole("cell", { name: "door, open" })).toBeVisible();
    await shot(page, "11-import-preview");
    await dialog.getByRole("button", { name: "3 行を取り込む" }).click();
    await expect(dialog.getByText("3 行を取り込みました", { exact: false })).toBeVisible();
    await shot(page, "12-import-done");
    const copy = await api.get(base + "/api/t1/channels/" + String(b) + "/export.csv");
    expect(await copy.text()).toBe(original);
    await dialog.getByRole("button", { name: "この取り込みを取り消す" }).click();
    await expect(dialog.getByText("取り込みを取り消しました。", { exact: false })).toBeVisible();
    const after = await api.get(base + "/api/t1/channels/" + String(b) + "/export.csv");
    expect((await after.text()).split("\r\n")).toHaveLength(2);
    await dialog.getByRole("button", { name: "閉じる" }).click();
    rmSync(path.dirname(file), { recursive: true, force: true });
  });

  await test.step("a backup is made and downloaded", async () => {
    await page.goto(base + "/admin/backups");
    await expect(page.getByText("バックアップはまだありません。")).toBeVisible();
    await page.getByRole("button", { name: "今すぐバックアップ" }).click();
    await expect(page.getByRole("status").filter({ hasText: "を作成しました。" })).toBeVisible();
    const row = page.getByRole("row", { name: /tomoshibi-.*-manual\.tar\.gz/ });
    await expect(row).toBeVisible();
    await shot(page, "13-backups");
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      row.getByRole("link", { name: /をダウンロード$/ }).click(),
    ]);
    expect(download.suggestedFilename()).toMatch(/^tomoshibi-\d{8}-\d{6}Z-manual\.tar\.gz$/);
    const archive = await download.path();
    expect(statSync(archive).size).toBeGreaterThan(1000);
    expect([...readFileSync(archive).subarray(0, 2)]).toEqual([0x1f, 0x8b]);
    await page.goto(base + "/admin/system");
    await expect(page.getByRole("heading", { name: "システム", level: 1 })).toBeVisible();
    await expect(page.getByText("ユーザー 3・チャネル 3", { exact: false })).toBeVisible();
    await shot(page, "14-system");
  });

  await test.step("a settings change takes effect", async () => {
    await page.goto(base + "/admin/settings");
    await expect(page.getByRole("heading", { name: "設定", level: 1 })).toBeVisible();
    await shot(page, "15-settings");
    await page.getByLabel(/^サーバーの名前/).fill("灯 テスト局");
    await page.getByRole("button", { name: "変更を保存（1 件）" }).click();
    await expect(page.getByText("保存しました。")).toBeVisible();
    await expect(page.getByRole("link", { name: "灯 テスト局" })).toBeVisible();
    await page.reload();
    await expect(page.getByRole("link", { name: "灯 テスト局" })).toBeVisible();
    // Open sign-up needs e-mail: the server refuses it without SMTP.
    await page.getByLabel(/^アカウント登録/).selectOption("open");
    await page.getByRole("button", { name: "変更を保存（1 件）" }).click();
    await expect(page.getByText("先に smtp.host", { exact: false })).toBeVisible();
    await page.getByRole("button", { name: "変更を取り消す" }).click();
    const meta = (await (await api.get(base + "/api/t1/meta")).json()) as {
      name: string;
      signup: string;
    };
    expect(meta).toMatchObject({ name: "灯 テスト局", signup: "closed" });
  });

  expect(violations, "Content Security Policy violations").toEqual([]);
  expect(pageErrors, "uncaught page errors").toEqual([]);
});
