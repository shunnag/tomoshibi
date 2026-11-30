// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../../i18n";
import { ja } from "../../i18n/ja";
import { ExportDialog } from "./ExportDialog";

beforeAll(() => {
  // jsdom has no modal dialogs: opening one only sets the open attribute.
  if (typeof HTMLDialogElement.prototype.showModal !== "function") {
    HTMLDialogElement.prototype.showModal = function (this: HTMLDialogElement) {
      this.setAttribute("open", "");
    };
  }
});

afterEach(cleanup);

describe("ExportDialog", () => {
  // Comments come from devices and imports: the download a person starts
  // here is meant for spreadsheets, so it is formula-safe unless they
  // turn it off (security review: CSV export formula injection). The API
  // default stays the raw form for round trips.
  it("starts with the spreadsheet-safe option on and explains it", () => {
    render(
      <I18nProvider locale="ja">
        <ExportDialog channel={{ id: 7, label: "温室" }} timezone="Asia/Tokyo" onClose={vi.fn()} />
      </I18nProvider>,
    );
    const safe = screen.getByRole("checkbox", { name: ja.exportDialog.spreadsheetSafe });
    expect((safe as HTMLInputElement).checked).toBe(true);
    expect(screen.getByText(ja.exportDialog.spreadsheetSafeHint)).toBeTruthy();
  });
});
