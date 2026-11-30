// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../../i18n";
import { listWindow, ListChart } from "./ListChart";
import type { ChartData, ChartRow, RowEditor } from "./types";

const t0 = new Date(2026, 10, 30, 10, 0, 0).getTime();
const row0: ChartRow = { ts: t0, seq: 1, values: { d1: 1.5 }, location: [0.03, 0.02] };
const row1: ChartRow = {
  ts: t0 + 60_000,
  seq: 2,
  values: { d1: 2 },
  comment: "door",
  hidden: true,
};
const rows: ChartRow[] = [row0, row1];
const data = (edit?: RowEditor): ChartData => ({
  series: [{ key: "d1", name: "temp", color: "#000", axis: 0, points: [] }],
  rows,
  ...(edit ? { edit } : {}),
});

function show(d: ChartData) {
  return render(
    <I18nProvider locale="ja">
      <ListChart data={d} ariaLabel="list" />
    </I18nProvider>,
  );
}

afterEach(cleanup);

describe("ListChart", () => {
  it("lists rows newest first with time, flag, fields, location and comment", () => {
    show(data());
    const body = screen.getAllByRole("row").slice(1);
    expect(body.map((r) => r.textContent)).toEqual([
      "2026/11/30 10:01:00非表示2door",
      "2026/11/30 10:00:00表示1.50.020.03",
    ]);
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("lets the owner toggle the flag and edit the comment", async () => {
    const save = vi.fn(() => Promise.resolve());
    show(data({ save }));
    const flag = screen.getByRole("checkbox", {
      name: "2026/11/30 10:00:00 のデータをグラフに表示する",
    });
    expect((flag as HTMLInputElement).checked).toBe(true);
    await act(async () => {
      fireEvent.click(flag);
      await Promise.resolve();
    });
    expect(save).toHaveBeenCalledWith(row0, { hidden: true });
    expect((flag as HTMLInputElement).checked).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "2026/11/30 10:01:00 のコメントを編集" }));
    const input = screen.getByRole("textbox", { name: "2026/11/30 10:01:00 のコメントを編集" });
    expect((input as HTMLInputElement).value).toBe("door");
    fireEvent.change(input, { target: { value: "" } });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
      await Promise.resolve();
    });
    expect(save).toHaveBeenLastCalledWith(row1, { comment: "" });
    expect(screen.queryByText("door")).toBeNull();
    // Focus returns to the row's edit button.
    expect(document.activeElement?.getAttribute("aria-label")).toBe(
      "2026/11/30 10:01:00 のコメントを編集",
    );
  });

  it("lets the rows decide again once they carry the edit", async () => {
    const save = vi.fn(() => Promise.resolve());
    const view = show(data({ save }));
    const flag = () =>
      screen.getByRole<HTMLInputElement>("checkbox", {
        name: "2026/11/30 10:00:00 のデータをグラフに表示する",
      });
    await act(async () => {
      fireEvent.click(flag());
      await Promise.resolve();
    });
    expect(flag().checked).toBe(false);
    // The tile reads again: the row is hidden now (the edit was stored).
    const stored: ChartRow[] = [{ ...row0, hidden: true }, row1];
    const again = (r: ChartRow[]) => (
      <I18nProvider locale="ja">
        <ListChart data={{ ...data({ save }), rows: r }} ariaLabel="list" />
      </I18nProvider>
    );
    view.rerender(again(stored));
    expect(flag().checked).toBe(false);
    // Later the row is shown again from elsewhere: the list follows.
    view.rerender(again([...rows]));
    expect(flag().checked).toBe(true);
  });

  it("puts a failed edit back and says so", async () => {
    const save = vi.fn(() => Promise.reject(new Error("no")));
    show(data({ save }));
    const flag = screen.getByRole("checkbox", {
      name: "2026/11/30 10:01:00 のデータをグラフに表示する",
    });
    expect((flag as HTMLInputElement).checked).toBe(false);
    await act(async () => {
      fireEvent.click(flag);
      await Promise.resolve();
    });
    expect((flag as HTMLInputElement).checked).toBe(false);
    expect(screen.getByRole("alert").textContent).toContain("保存できませんでした");
  });
});

describe("listWindow", () => {
  it("renders every row of short lists", () => {
    expect(listWindow(150, 4000, 300)).toEqual({ start: 0, end: 150 });
  });

  it("renders the rows in view with overscan for long lists", () => {
    expect(listWindow(3000, 0, 320)).toEqual({ start: 0, end: 23 });
    const w = listWindow(3000, 32 * 1001, 320);
    expect(w.start).toBe(1000 - 12);
    expect(w.end).toBe(1000 + 11 + 12);
    expect(listWindow(3000, 32 * 3000, 320).end).toBe(3000);
  });
});
