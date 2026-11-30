// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect } from "react";
import { useT } from "../i18n";

/** useDocumentTitle sets "<title> - Tomoshibi" while the page is shown. */
export function useDocumentTitle(title: string | undefined) {
  const t = useT();
  useEffect(() => {
    document.title = title ? title + " - " + t.app.name : t.app.name;
  }, [title, t.app.name]);
}
