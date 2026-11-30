// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { dictionaries } from "./index";

function keyPaths(value: unknown, prefix = ""): string[] {
  if (typeof value !== "object" || value === null) {
    return [prefix];
  }
  return Object.entries(value).flatMap(([k, v]) => keyPaths(v, prefix ? prefix + "." + k : k));
}

describe("i18n dictionaries", () => {
  const ja = keyPaths(dictionaries.ja).sort();

  it("have identical key sets in every locale", () => {
    for (const [locale, dict] of Object.entries(dictionaries)) {
      expect(keyPaths(dict).sort(), locale).toEqual(ja);
    }
  });

  it("have no empty strings", () => {
    for (const dict of Object.values(dictionaries)) {
      const walk = (v: unknown): void => {
        if (typeof v === "string") {
          expect(v.trim().length).toBeGreaterThan(0);
        } else if (typeof v === "object" && v !== null) {
          Object.values(v).forEach(walk);
        }
      };
      walk(dict);
    }
  });
});
