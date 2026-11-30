// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { en } from "./en";
import { ja, type Messages } from "./ja";

export type Locale = "ja" | "en";

export const locales: readonly Locale[] = ["ja", "en"];

export const dictionaries: Record<Locale, Messages> = { ja, en };

const storageKey = "tomoshibi.locale";

interface I18n {
  locale: Locale;
  t: Messages;
  setLocale: (l: Locale) => void;
}

const I18nContext = createContext<I18n>({ locale: "ja", t: ja, setLocale: () => undefined });

/** initialLocale: the stored choice, else Japanese (the default locale). */
export function initialLocale(): Locale {
  try {
    const stored = localStorage.getItem(storageKey);
    if (stored === "ja" || stored === "en") {
      return stored;
    }
  } catch {
    // storage unavailable (private mode): keep the default
  }
  return "ja";
}

export function I18nProvider({ locale, children }: { locale?: Locale; children: ReactNode }) {
  const [current, setCurrent] = useState<Locale>(() => locale ?? initialLocale());
  const setLocale = useCallback((l: Locale) => {
    setCurrent(l);
    try {
      localStorage.setItem(storageKey, l);
    } catch {
      // not persisted
    }
  }, []);
  useEffect(() => {
    document.documentElement.lang = current;
  }, [current]);
  const value = useMemo(
    () => ({ locale: current, t: dictionaries[current], setLocale }),
    [current, setLocale],
  );
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

/** useT returns the message dictionary of the active locale. */
export function useT(): Messages {
  return useContext(I18nContext).t;
}

/** useLocale returns the active locale and its setter. */
export function useLocale(): [Locale, (l: Locale) => void] {
  const { locale, setLocale } = useContext(I18nContext);
  return [locale, setLocale];
}

/** fmt fills {name} placeholders of a message. */
export function fmt(message: string, vars: Record<string, string | number>): string {
  return message.replace(/\{(\w+)\}/g, (m, k: string) => {
    const v = vars[k];
    return v === undefined ? m : String(v);
  });
}
