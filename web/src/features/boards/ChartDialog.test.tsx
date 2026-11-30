// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { I18nProvider } from "../../i18n";
import { PointsHint } from "./ChartDialog";

afterEach(cleanup);

describe("PointsHint", () => {
  it("states the cap of read.max_rows", () => {
    render(
      <I18nProvider locale="ja">
        <PointsHint id="h" value="300" max={3000} />
      </I18nProvider>,
    );
    expect(document.getElementById("h")?.textContent).toContain("1〜3000 件");
    expect(document.getElementById("h")?.textContent).toContain("read.max_rows");
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("warns when a stored count exceeds the cap", () => {
    render(
      <I18nProvider locale="en">
        <PointsHint id="h" value="6000" max={3000} />
      </I18nProvider>,
    );
    expect(screen.getByRole("status").textContent).toBe(
      "6000 points is more than the limit of 3000: the chart shows only the newest 3000. Enter 3000 or less to save.",
    );
  });
});
