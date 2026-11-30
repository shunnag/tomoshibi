// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { describe, expect, it } from "vitest";
import { dictionaries, fmt } from "./index";

function keyPaths(value: unknown, prefix = ""): string[] {
  if (typeof value !== "object" || value === null) {
    return [prefix];
  }
  return Object.entries(value).flatMap(([k, v]) => keyPaths(v, prefix ? prefix + "." + k : k));
}

function placeholders(value: unknown, prefix = ""): string[] {
  if (typeof value === "string") {
    return [...value.matchAll(/\{(\w+)\}/g)].map((m) => prefix + ":" + (m[1] ?? "")).sort();
  }
  if (typeof value === "object" && value !== null) {
    return Object.entries(value).flatMap(([k, v]) =>
      placeholders(v, prefix ? prefix + "." + k : k),
    );
  }
  return [];
}

describe("i18n dictionaries", () => {
  const ja = keyPaths(dictionaries.ja).sort();

  it("have identical key sets in every locale", () => {
    for (const [locale, dict] of Object.entries(dictionaries)) {
      expect(keyPaths(dict).sort(), locale).toEqual(ja);
    }
  });

  it("use the same placeholders in every locale", () => {
    const want = placeholders(dictionaries.ja).sort();
    for (const [locale, dict] of Object.entries(dictionaries)) {
      expect(placeholders(dict).sort(), locale).toEqual(want);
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

describe("fmt", () => {
  it("fills placeholders and keeps unknown ones", () => {
    expect(fmt("{a} and {b} and {c}", { a: 1, b: "x" })).toBe("1 and x and {c}");
  });
});
