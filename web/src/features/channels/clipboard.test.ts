// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { afterEach, describe, expect, it, vi } from "vitest";
import { copyText } from "./clipboard";

describe("copyText", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("uses the Clipboard API in a secure context", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    expect(await copyText("abc")).toBe(true);
    expect(writeText).toHaveBeenCalledWith("abc");
  });

  it("falls back to the copy command on plain HTTP", async () => {
    vi.stubGlobal("isSecureContext", false);
    let copied = "";
    const exec = vi.fn(() => {
      copied = document.querySelector("textarea")?.value ?? "";
      return true;
    });
    Object.defineProperty(document, "execCommand", { value: exec, configurable: true });
    const button = document.createElement("button");
    document.body.appendChild(button);
    button.focus();
    expect(await copyText("key-value")).toBe(true);
    expect(document.activeElement).toBe(button);
    button.remove();
    expect(exec).toHaveBeenCalledWith("copy");
    expect(copied).toBe("key-value");
    expect(document.querySelector("textarea")).toBeNull();
  });

  it("reports failure when nothing can copy", async () => {
    vi.stubGlobal("isSecureContext", false);
    Object.defineProperty(document, "execCommand", {
      value: () => {
        throw new Error("unsupported");
      },
      configurable: true,
    });
    expect(await copyText("x")).toBe(false);
  });
});
