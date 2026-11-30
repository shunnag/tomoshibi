// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Light/dark theme: "system" follows prefers-color-scheme; an explicit
// choice is stored and applied as <html data-theme>. The colours are CSS
// custom properties in styles/global.css.
import { useSyncExternalStore } from "react";

export type ThemeChoice = "system" | "light" | "dark";
export type Theme = "light" | "dark";

const storageKey = "tomoshibi.theme";
const listeners = new Set<() => void>();

function stored(): ThemeChoice {
  try {
    const v = localStorage.getItem(storageKey);
    if (v === "light" || v === "dark") {
      return v;
    }
  } catch {
    // storage unavailable
  }
  return "system";
}

let choice: ThemeChoice = typeof window === "undefined" ? "system" : stored();

function systemDark(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-color-scheme: dark)").matches;
}

function apply() {
  const el = document.documentElement;
  if (choice === "system") {
    el.removeAttribute("data-theme");
  } else {
    el.setAttribute("data-theme", choice);
  }
}

function notify() {
  for (const l of listeners) {
    l();
  }
}

/** initTheme applies the stored choice and follows system changes. */
export function initTheme() {
  apply();
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", notify);
}

export function setThemeChoice(c: ThemeChoice) {
  choice = c;
  try {
    if (c === "system") {
      localStorage.removeItem(storageKey);
    } else {
      localStorage.setItem(storageKey, c);
    }
  } catch {
    // not persisted
  }
  apply();
  notify();
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

/** useThemeChoice returns the stored choice. */
export function useThemeChoice(): ThemeChoice {
  return useSyncExternalStore(
    subscribe,
    () => choice,
    () => "system",
  );
}

/** useTheme returns the effective theme (for canvas charts). */
export function useTheme(): Theme {
  return useSyncExternalStore(
    subscribe,
    () => (choice === "system" ? (systemDark() ? "dark" : "light") : choice),
    () => "light",
  );
}
