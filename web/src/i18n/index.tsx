// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { createContext, useContext, type ReactNode } from "react";
import { en } from "./en";
import { ja, type Messages } from "./ja";

export type Locale = "ja" | "en";

export const dictionaries: Record<Locale, Messages> = { ja, en };

const I18nContext = createContext<Messages>(ja);

export function I18nProvider({
  locale = "ja",
  children,
}: {
  locale?: Locale;
  children: ReactNode;
}) {
  return <I18nContext.Provider value={dictionaries[locale]}>{children}</I18nContext.Provider>;
}

/** useT returns the message dictionary of the active locale. */
export function useT(): Messages {
  return useContext(I18nContext);
}
