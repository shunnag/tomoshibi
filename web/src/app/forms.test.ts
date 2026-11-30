// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { en } from "../i18n/en";
import { ja } from "../i18n/ja";
import { fieldMessage } from "./forms";

describe("fieldMessage", () => {
  it("explains a refused private notification target", () => {
    expect(fieldMessage(ja, "param", "private_target")).toBe(ja.errors.privateTarget);
    expect(fieldMessage(en, "param", "private_target")).toContain("private address");
    expect(fieldMessage(ja, "param", "invalid")).toBe(ja.errors.invalid);
  });
});
